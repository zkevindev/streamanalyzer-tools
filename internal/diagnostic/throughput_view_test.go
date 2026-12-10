package diagnostic

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestThroughputSplitIsAViewNotAnArchiveRewrite(t *testing.T) {
	for _, tc := range []struct {
		proto         string
		a, b          int64
		first, second string
		seenA, seenB  bool
	}{
		{ProtocolHLS, 100, 0, "主分片", "独立音频分片", true, false},
		{ProtocolHLS, 100, 20, "主分片", "独立音频分片", true, true},
		{ProtocolDASH, 20, 2, "非音频表示分片", "音频表示分片", true, true},
		{ProtocolHTTPFLV, 0, 5, "视频", "音频", false, true},
		{ProtocolRTSPS, 100, 20, "视频", "音频", true, true},
		{ProtocolHTTPTS, 0, 0, "", "", false, false}, {ProtocolUDPTS, 0, 0, "", "", false, false}, {ProtocolRTPTS, 0, 0, "", "", false, false},
		{"future", 0, 0, "", "", false, false},
	} {
		r := Report{Manifest: Manifest{Protocol: tc.proto}, Throughput: &ThroughputReport{Version: "throughput/1", Samples: []ThroughputSample{{DurationMS: 125, MediaBytes: 120, VideoBytes: tc.a, AudioBytes: tc.b}}}}
		before, _ := json.Marshal(r)
		v := throughputSplit(r)
		if v.First != tc.first || v.Second != tc.second || v.FirstObserved != tc.seenA || v.SecondObserved != tc.seenB {
			t.Fatalf("%s: %+v", tc.proto, v)
		}
		var out bytes.Buffer
		if err := RenderHTML(&out, r, nil, ""); err != nil {
			t.Fatal(err)
		}
		h := out.String()
		if !strings.Contains(h, v.Note) {
			t.Fatalf("%s missing measurement boundary", tc.proto)
		}
		if tc.first == "" {
			if !strings.Contains(h, "未拆分") || strings.Contains(h, "<th>视频字节</th>") {
				t.Fatalf("%s claims an unmeasured split", tc.proto)
			}
		} else if !strings.Contains(h, "<th>"+tc.first+"字节</th>") || (!tc.seenB && !strings.Contains(h, "<td>"+v.Missing+"</td>")) {
			t.Fatal(tc.proto)
		}
		after, _ := json.Marshal(r)
		if !bytes.Equal(before, after) || bytes.Contains(after, []byte("throughput_split")) {
			t.Fatal("changed raw report")
		}
	}
}
