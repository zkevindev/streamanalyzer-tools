package diagnostic

import (
	"fmt"
	"slices"

	"streamanalyzer/internal/hlsdelivery/m3u8"
)

// HLSWindow describes only the main media rendition. A master snapshot or an
// audio playlist must not move its live edge or count toward VOD coverage.
type HLSWindow struct {
	UnobservedWindows int           `json:"unobserved_windows,omitempty"`
	Snapshots         int           `json:"snapshots"`
	Mode              string        `json:"mode"`
	Ended             bool          `json:"ended"`
	Segments          int           `json:"segments"`
	FirstStart        int           `json:"first_start"`
	LastStart         int           `json:"last_start"`
	FirstEdge         *int          `json:"first_edge,omitempty"`
	LastEdge          *int          `json:"last_edge,omitempty"`
	Advances          int           `json:"advances"`
	Regressions       int           `json:"regressions"`
	DurationMS        *int64        `json:"duration_ms,omitempty"`
	FirstUnavailable  *HLSTimeRange `json:"first_unavailable,omitempty"`
}

type HLSTimeRange struct {
	Kind     string `json:"kind"`
	Sequence int    `json:"sequence"`
	StartMS  int64  `json:"start_ms"`
	EndMS    int64  `json:"end_ms"`
}

func (w *HLSWindow) observe(pl *m3u8.Playlist) {
	if w.Snapshots == 0 {
		w.FirstStart = pl.MediaSequence
		switch {
		case pl.Type == "EVENT":
			w.Mode = "event"
		case pl.Type == "VOD" || pl.EndList:
			w.Mode = "vod"
		default:
			w.Mode = "live"
		}
	}
	w.Snapshots++
	count := len(pl.Segments)
	if count > 0 {
		edge := pl.Segments[count-1].Sequence
		if w.FirstEdge == nil {
			w.FirstEdge = &edge
		}
		if w.LastEdge != nil {
			if pl.MediaSequence > *w.LastEdge && pl.MediaSequence-*w.LastEdge > 1 {
				w.UnobservedWindows++
			}
			switch {
			case edge < *w.LastEdge || pl.MediaSequence < w.LastStart:
				w.Regressions++
			case edge > *w.LastEdge:
				w.Advances++
			}
		}
		w.LastEdge = &edge
	}
	w.LastStart, w.Ended, w.Segments = pl.MediaSequence, pl.EndList, count
	if w.Mode == "vod" && count > 0 {
		w.DurationMS = hlsDuration(pl.Segments)
	}
}

func hlsDuration(segments []m3u8.Segment) *int64 {
	var ms int64
	for _, s := range segments {
		d := hlsMS(s.Duration)
		if d == 0 {
			return nil
		}
		ms += d
	}
	return &ms
}

func (w *HLSWindow) unavailable(pl *m3u8.Playlist, index int, kind string) {
	if w.Mode != "vod" || w.FirstUnavailable != nil {
		return
	}
	start := hlsDuration(pl.Segments[:index])
	duration := hlsMS(pl.Segments[index].Duration)
	if start != nil && duration > 0 {
		w.FirstUnavailable = &HLSTimeRange{kind, pl.Segments[index].Sequence, *start, *start + duration}
	}
}

type HLSFocus struct {
	Window    HLSWindow       `json:"window"`
	ModeLabel string          `json:"mode_label"`
	Scope     string          `json:"scope"`
	Primary   HLSConclusion   `json:"primary"`
	Other     []HLSConclusion `json:"other,omitempty"`
}

type HLSConclusion = ReportConclusion

type ReportConclusion struct {
	Code       string   `json:"code"`
	State      string   `json:"state"` // problem, limited or observed (never a promise of playback)
	Title      string   `json:"title"`
	Evidence   string   `json:"evidence"`
	Next       string   `json:"next"`
	FindingIDs []string `json:"finding_ids,omitempty"`
}

// Rebuild from typed observations; never depend on localized finding text to
// choose the conclusion. Rules are listed in initial investigation order.
func refreshHLSFocus(r *Report) {
	f := r.HLSFocus
	if f == nil || r.HLS == nil {
		return
	}
	m, w := r.HLS, f.Window
	main := m.SegmentsCaptured - m.AudioSegmentsCaptured
	switch w.Mode {
	case "vod":
		f.ModeLabel = "点播 / 静态清单"
		f.Scope = fmt.Sprintf("主路已取回 %d / %d 个分片", main, w.Segments)
		if w.DurationMS != nil {
			f.Scope += fmt.Sprintf(" · 清单声明 %.2f 秒", float64(*w.DurationMS)/1000)
		}
		f.Scope += "。采集验证分片可达性，不代表逐帧解码或实际拖动播放成功。"
	case "live", "event":
		f.ModeLabel = "直播"
		if w.Mode == "event" {
			f.ModeLabel = "事件直播"
		}
		f.Scope = fmt.Sprintf("主路 %d 次清单快照", w.Snapshots)
		if w.FirstEdge != nil && w.LastEdge != nil {
			f.Scope += fmt.Sprintf(" · 首次窗口 #%d–#%d，末次 #%d–#%d", w.FirstStart, *w.FirstEdge, w.LastStart, *w.LastEdge)
		}
		f.Scope += "。观察完整分片的发布，不据此判断播放器是否卡顿。"
	default:
		f.ModeLabel, f.Scope = "模式待确认", "未取得主路媒体清单，无法判断是直播还是点播。"
	}
	var results []HLSConclusion
	add := func(code, state, title, evidence, next string, ids []string) {
		results = append(results, HLSConclusion{code, state, title, evidence, next, ids})
	}
	finding := func(code, state, title, next string, codes ...string) {
		var ids []string
		var example *Finding
		mainTrack := func(f *Finding) bool { return len(f.Evidence) > 0 && f.Evidence[0].Rendition == hlsMain }
		for i := range r.Findings {
			item := &r.Findings[i]
			if !slices.Contains(codes, item.Code) {
				continue
			}
			ids = append(ids, item.ID)
			if example == nil || !mainTrack(example) && mainTrack(item) {
				example = item
			}
		}
		if example == nil {
			return
		}
		evidence := example.Message
		if len(example.Evidence) > 0 {
			ev := example.Evidence[0]
			rendition := ""
			switch ev.Rendition {
			case hlsAudio:
				rendition = "独立音轨"
			case hlsMain:
				rendition = "主路"
			}
			if rendition != "" {
				evidence = rendition + "：" + evidence
			}
			if code == "playlist" || code == "init" || code == "segment" {
				switch ev.HTTPStatus {
				case 401, 403:
					next = "先核对该资源的签名有效期、授权范围和请求头，再用与播放端相同的条件复查。"
				case 404, 410:
					next = "在源站查同一资源是否已发布或已清理，再对比 CDN 是否仍返回旧清单或缓存了错误响应。"
				default:
					if ev.HTTPStatus >= 500 {
						next = "先对照该次请求在 CDN 和源站的状态码；检查同一时刻的回源与服务错误日志。"
					}
				}
			}
			if code == "segment" && ev.Sequence != nil {
				title = fmt.Sprintf("%s分片 #%d 未完整取回", rendition, *ev.Sequence)
				if ev.HTTPStatus >= 400 {
					title = fmt.Sprintf("%s分片 #%d 返回 HTTP %d", rendition, *ev.Sequence, ev.HTTPStatus)
				}
			}
			if a := w.FirstUnavailable; a != nil && mainTrack(example) && ev.Sequence != nil && a.Sequence == *ev.Sequence &&
				(code == "segment" && a.Kind == hlsSegment || code == "gap" && a.Kind == hlsGap) {
				evidence = fmt.Sprintf("受影响的点播区间约为 %.2f–%.2f 秒（按清单 EXTINF 估算）。", float64(a.StartMS)/1000, float64(a.EndMS)/1000)
			}
		}
		add(code, state, title, evidence, next, ids)
	}
	finding("playlist", "problem", "播放清单读取失败", "先复查失败的是入口、选中变体还是独立音轨清单，再对照相同请求的状态和响应。", "hls_playlist_fetch_failed", "hls_playlist_invalid")
	finding("init", "problem", "初始化段取回失败，依赖它的分片可能无法解码", "复查 EXT-X-MAP 指向的对象及字节范围；先取回初始化段，再检查媒体分片。", "hls_init_fetch_failed")
	finding("segment", "problem", "媒体分片没有完整取回", "用相同请求条件复查该序号及相邻分片；若为点播，同时核对发布清单与存储中的对象。", "hls_segment_fetch_failed")
	// The playback proxy and independent capture are different connections.
	// Group repeated retries for the same symptom without claiming a current outage.
	if n := r.PlayerNetwork; n != nil {
		var first *PlayerNetworkRequest
		count := 0
		for i := range n.Requests {
			q := &n.Requests[i]
			switch q.Outcome {
			case "http_error", "transport_error", "timeout":
				if first == nil {
					first = q
				}
				count++
			}
		}
		if first != nil {
			kind := playerNetworkKindLabel(first.Kind)
			evidence := fmt.Sprintf("播放代理记录到 %d 次失败请求；首次是 #%d %s（%s）", count, first.Number, kind, playerNetworkOutcomeLabel(first.Outcome))
			if first.HTTPStatus != 0 {
				evidence += fmt.Sprintf("，HTTP %d", first.HTTPStatus)
			}
			add("playback_request", "problem", "实际播放连接出现资源请求失败", evidence+"。", "在播放请求明细中定位该编号，检查同一资源重试是否成功，并对照当时的缓冲。", nil)
		}
	}
	finding("player_error", "problem", "本机播放器报错", "查看播放代理对应请求和播放器错误；独立采样成功不代表播放连接成功。", "player_error")
	if (w.Mode == "event" || w.Mode == "live") && w.Regressions > 0 {
		add("regression", "problem", "直播窗口出现序号回退", fmt.Sprintf("主路相邻快照中有 %d 次起始或末尾序号向后移动。", w.Regressions), "对比回退前后的同一变体清单，核对源站发布序号及缓存返回的版本。", nil)
	}
	finding("publication", "problem", "采样期间直播清单曾停更", "对比同一变体的源站与分发清单，检查发布时刻、缓存和转码输出。", "hls_playlist_stalled")
	finding("gap", "problem", "清单明确标记了缺失分片", "核对 EXT-X-GAP 对应内容是否按预期缺失，并检查该区间前后的连续播放。", "hls_segment_gap")
	finding("playback", "problem", "本机观测到播放卡顿", "对照卡顿时间的播放请求和缓冲变化，不要把独立采样连接当成播放器连接。", "player_stall")
	finding("timeline", "problem", "分片的时长或独立解码声明不符", "在异常序号附近核对 EXTINF、容器时间戳及首个关键帧，再从该位置试播。", "hls_segment_duration_drift", "hls_non_independent_segment")
	finding("slow", "problem", "分片下载慢于其媒体时长", "比较同一分片的等待首字节和传输耗时，并对照相邻分片及播放缓冲。", "hls_segment_slow")
	finding("startup", "problem", "本机播放器首帧偏慢", "对照首个可用分片、首个关键帧与浏览器首次呈帧时刻。", "player_slow_first_screen")
	if (w.Mode == "live" || w.Mode == "event") && w.UnobservedWindows > 0 {
		add("window_jump", "limited", "相邻直播窗口之间有未观测的序号", fmt.Sprintf("前后窗口之间出现 %d 次序号空档；不能据此断定源端丢片。", w.UnobservedWindows), "对照这段时间的清单刷新间隔和分片下载耗时；必要时在源站旁同步采样。", nil)
	}
	finding("player_unverified", "limited", "未验证本机实际播放", "手动开始播放，或换用支持该编码的播放器后重新采样。", "player_autoplay_blocked", "player_unsupported")
	if len(results) == 0 {
		switch {
		case w.Snapshots == 0 || w.Segments == 0 || main == 0:
			add("insufficient", "limited", "还不能判断媒体是否可用", "没有同时取得含完整分片的主路清单和媒体对象。", "延长采样，先确认媒体清单及首个完整分片均可读取。", nil)
		case w.Mode == "vod" && (!w.Ended || main < w.Segments || r.Manifest.Observation.EndReason != "eof"):
			add("partial", "limited", "只验证了点播内容的一部分", fmt.Sprintf("清单结束标记：%s；主路取回 %d / %d 个分片。", map[bool]string{true: "有", false: "无"}[w.Ended], main, w.Segments), "核对 ENDLIST；若采样提前结束，延长采样或调高证据预算后再查缺失区间。", nil)
		case w.Mode == "vod":
			add("complete", "observed", "点播清单已封口，所列主路分片均已取回", "已读到 EXT-X-ENDLIST，取回主路从首片到末片的全部对象。", "若用户在拖动时仍有异常，在对应时间点试播，并对照目标分片和关键帧。", nil)
		case w.Ended:
			add("ended", "observed", "直播清单已封口", "末次媒体清单含 EXT-X-ENDLIST，不再发布新片不等于停更。", "如本应继续直播，核对发布端是否按预期发送了结束标记。", nil)
		case w.Advances > 0:
			add("advancing", "observed", "采样期间有新分片发布", fmt.Sprintf("主路末尾序号在相邻快照中向前推进 %d 次。", w.Advances), "若仍反馈卡顿，使用同步播放器采样，对照播放缓冲与实际分片请求。", nil)
		default:
			add("short_window", "limited", "尚未证实直播是否持续发布", "当前窗口没有看到序号推进，也未达到可判定停更的观测条件。", "延长采样至至少三个目标分片时长之后，再比较末尾序号。", nil)
		}
	}
	f.Primary, f.Other = results[0], results[1:]
}
