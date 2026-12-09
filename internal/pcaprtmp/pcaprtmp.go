package pcaprtmp

import (
	"bytes"
	"context"
	"io"
	"sort"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"streamanalyzer/internal/capturefile"
)

// Direction indicates which side carries media payload for RTMP.
// - Pull: client plays, media goes server->client.
// - Push: client publishes, media goes client->server.
type Direction string

const (
	DirectionUnknown Direction = ""
	DirectionPull    Direction = "pull"
	DirectionPush    Direction = "push"
)

type FlowMeta struct {
	HasSYN       bool
	SYNCount     int
	TCPPktCount  int
	PayloadBytes int

	ServerIP   string
	ServerPort layers.TCPPort
	ClientIP   string
	ClientPort layers.TCPPort
}

type Flow struct {
	Meta FlowMeta

	// Assembled bi-directional TCP payload stream.
	ClientToServer []byte
	ServerToClient []byte
}

// Options controls flow selection and direction detection.
type Options struct {
	ServerPort layers.TCPPort

	// RequireSYN enforces: if a TCP flow doesn't include SYN packets, skip it.
	RequireSYN bool

	// DetectLimitBytes limits scan length for "play/publish" keywords.
	DetectLimitBytes int
}

func DefaultOptions(serverPort layers.TCPPort) Options {
	return Options{
		ServerPort:       serverPort,
		RequireSYN:       true,
		DetectLimitBytes: 64 * 1024,
	}
}

// ExtractFlowsFromPCAP extracts RTMP candidate TCP flows from pcap/pcapng files,
// and assembles payload streams for both directions.
//
// It is intentionally strict about gaps: if a direction has missing segments, the flow
// will be returned without assembled bytes for that direction.
func ExtractFlowsFromPCAP(pcapPath string, opt Options) ([]Flow, error) {
	return ExtractFlowsFromPCAPContext(context.Background(), pcapPath, opt)
}

// ExtractFlowsFromPCAPContext checks cancellation in both file passes.
func ExtractFlowsFromPCAPContext(ctx context.Context, pcapPath string, opt Options) ([]Flow, error) {
	selected, err := pass1CollectFlows(ctx, pcapPath, opt)
	if err != nil {
		return nil, err
	}
	if len(selected) == 0 {
		return nil, nil
	}

	segs, err := pass2CollectSegments(ctx, pcapPath, opt, selected)
	if err != nil {
		return nil, err
	}

	type keyed struct {
		key  connKey
		meta FlowMeta
	}
	keys := make([]keyed, 0, len(selected))
	for k, m := range selected {
		keys = append(keys, keyed{key: k, meta: m})
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i].meta, keys[j].meta
		if a.ServerIP != b.ServerIP {
			return a.ServerIP < b.ServerIP
		}
		if a.ServerPort != b.ServerPort {
			return a.ServerPort < b.ServerPort
		}
		if a.ClientIP != b.ClientIP {
			return a.ClientIP < b.ClientIP
		}
		return a.ClientPort < b.ClientPort
	})

	out := make([]Flow, 0, len(keys))
	for _, item := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fs := segs[item.key]
		cbytes, okC := assembleSegments(fs.clientToServer)
		sbytes, okS := assembleSegments(fs.serverToClient)

		flow := Flow{
			Meta: item.meta,
		}
		if okC {
			flow.ClientToServer = cbytes
		}
		if okS {
			flow.ServerToClient = sbytes
		}
		out = append(out, flow)
	}
	return out, nil
}

// DetectDirection tries to determine push/pull from client->server payload.
// If it can't detect by keywords, it falls back to comparing post-skip sizes.
func DetectDirection(flow Flow, handshakeSkip int, detectLimit int) Direction {
	limit := detectLimit
	if limit <= 0 {
		limit = 64 * 1024
	}
	blob := flow.ClientToServer
	if len(blob) > limit {
		blob = blob[:limit]
	}

	playIdx := bytes.Index(blob, []byte("play"))
	pubIdx := bytes.Index(blob, []byte("publish"))

	switch {
	case pubIdx >= 0 && (playIdx < 0 || pubIdx < playIdx):
		return DirectionPush
	case playIdx >= 0 && pubIdx < 0:
		return DirectionPull
	case playIdx >= 0 && pubIdx >= 0 && playIdx < pubIdx:
		return DirectionPull
	}

	cRem := len(flow.ClientToServer)
	if cRem > handshakeSkip {
		cRem -= handshakeSkip
	} else {
		cRem = 0
	}
	sRem := len(flow.ServerToClient)
	if sRem > handshakeSkip {
		sRem -= handshakeSkip
	} else {
		sRem = 0
	}
	if sRem >= cRem {
		return DirectionPull
	}
	return DirectionPush
}

// --- Internal helpers (adapted from the example tool) ---

type ipPort struct {
	ip   string
	port layers.TCPPort
}

type connKey struct {
	a ipPort
	b ipPort
}

type tcpSeg struct {
	seq  uint32
	data []byte
}

type flowSegs struct {
	clientToServer []tcpSeg
	serverToClient []tcpSeg
}

func makeConnKey(ip1 string, port1 layers.TCPPort, ip2 string, port2 layers.TCPPort) connKey {
	a := ipPort{ip: ip1, port: port1}
	b := ipPort{ip: ip2, port: port2}
	if a.ip < b.ip || (a.ip == b.ip && a.port < b.port) {
		return connKey{a: a, b: b}
	}
	return connKey{a: b, b: a}
}

func pass1CollectFlows(ctx context.Context, pcapPath string, opt Options) (map[connKey]FlowMeta, error) {
	source, err := capturefile.Open(pcapPath)
	if err != nil {
		return nil, err
	}
	defer source.Close()

	selected := make(map[connKey]FlowMeta)
	for {
		packet, err := source.Next(ctx)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		srcIP, dstIP, tcp, ok := decodedTCP(packet)
		if !ok {
			continue
		}

		srcPort, dstPort := tcp.SrcPort, tcp.DstPort
		if srcPort != opt.ServerPort && dstPort != opt.ServerPort {
			continue
		}

		// Determine server/client for this packet.
		var serverIPStr, clientIPStr string
		var clientPort layers.TCPPort
		if srcPort == opt.ServerPort {
			serverIPStr = srcIP
			clientIPStr = dstIP
			clientPort = dstPort
		} else {
			serverIPStr = dstIP
			clientIPStr = srcIP
			clientPort = srcPort
		}

		k := makeConnKey(srcIP, srcPort, dstIP, dstPort)
		meta := selected[k]
		if !meta.HasSYN && tcp.SYN {
			meta.HasSYN = true
		}
		meta.TCPPktCount++
		if tcp.SYN {
			meta.SYNCount++
		}
		meta.PayloadBytes += len(tcp.Payload)
		if meta.ServerIP == "" {
			meta.ServerIP = serverIPStr
			meta.ServerPort = opt.ServerPort
			meta.ClientIP = clientIPStr
			meta.ClientPort = clientPort
		}
		selected[k] = meta
	}

	// Filter: require SYN if configured.
	out := make(map[connKey]FlowMeta, len(selected))
	for k, meta := range selected {
		if opt.RequireSYN && !meta.HasSYN {
			continue
		}
		if meta.ServerIP == "" || meta.ClientIP == "" || meta.ClientPort == 0 {
			continue
		}
		out[k] = meta
	}
	return out, nil
}

func pass2CollectSegments(ctx context.Context, pcapPath string, opt Options, selected map[connKey]FlowMeta) (map[connKey]flowSegs, error) {
	source, err := capturefile.Open(pcapPath)
	if err != nil {
		return nil, err
	}
	defer source.Close()

	segs := make(map[connKey]flowSegs, len(selected))

	for {
		packet, err := source.Next(ctx)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		srcIP, dstIP, tcp, ok := decodedTCP(packet)
		if !ok {
			continue
		}
		srcPort, dstPort := tcp.SrcPort, tcp.DstPort
		if srcPort != opt.ServerPort && dstPort != opt.ServerPort {
			continue
		}
		if len(tcp.Payload) == 0 {
			continue
		}

		k := makeConnKey(srcIP, srcPort, dstIP, dstPort)
		meta, ok := selected[k]
		if !ok {
			continue
		}

		// Direction based on endpoints.
		switch {
		case srcIP == meta.ClientIP && dstIP == meta.ServerIP &&
			srcPort == meta.ClientPort && dstPort == meta.ServerPort:
			segs[k] = appendSeg(segs[k], false, dataSeq(tcp), tcp.Payload)
		case srcIP == meta.ServerIP && dstIP == meta.ClientIP &&
			srcPort == meta.ServerPort && dstPort == meta.ClientPort:
			segs[k] = appendSeg(segs[k], true, dataSeq(tcp), tcp.Payload)
		default:
			// ignore
		}
	}
	return segs, nil
}

func appendSeg(fs flowSegs, serverToClient bool, seq uint32, payload []byte) flowSegs {
	cp := make([]byte, len(payload))
	copy(cp, payload)
	seg := tcpSeg{seq: seq, data: cp}
	if serverToClient {
		fs.serverToClient = append(fs.serverToClient, seg)
	} else {
		fs.clientToServer = append(fs.clientToServer, seg)
	}
	return fs
}

func assembleSegments(segments []tcpSeg) ([]byte, bool) {
	if len(segments) == 0 {
		return nil, false
	}
	sort.Slice(segments, func(i, j int) bool { return segments[i].seq < segments[j].seq })

	currentEnd := segments[0].seq
	var out bytes.Buffer

	for _, seg := range segments {
		segStart := seg.seq
		segLen := uint32(len(seg.data))
		if segLen == 0 {
			continue
		}
		segEnd := segStart + segLen

		if segEnd <= currentEnd {
			continue
		}
		if segStart > currentEnd {
			return nil, false
		}

		startOffset := currentEnd - segStart
		if startOffset > uint32(len(seg.data)) {
			return nil, false
		}
		out.Write(seg.data[startOffset:])
		currentEnd = segEnd
	}
	return out.Bytes(), true
}

func decodedTCP(packet gopacket.Packet) (string, string, *layers.TCP, bool) {
	network := packet.NetworkLayer()
	tcp, ok := packet.TransportLayer().(*layers.TCP)
	if !ok || network == nil {
		return "", "", nil, false
	}
	src, dst := network.NetworkFlow().Endpoints()
	return src.String(), dst.String(), tcp, true
}

func dataSeq(tcp *layers.TCP) uint32 {
	// SYN itself occupies one sequence number, including on a SYN with data.
	if tcp.SYN {
		return tcp.Seq + 1
	}
	return tcp.Seq
}
