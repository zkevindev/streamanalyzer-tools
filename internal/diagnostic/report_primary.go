package diagnostic

import "fmt"

// primaryForDisplay never revises a stored assessment, finding, ID or archive.
// A code selects the direction; localized messages are evidence, never classifiers.
func primaryForDisplay(r Report) *ReportConclusion {
	if r.Manifest.Protocol == ProtocolHLS || r.Manifest.Protocol == "" {
		return nil
	}
	obs := r.Manifest.Observation
	classify := func(code string) string {
		if code == "rtsp_capture_failed" {
			detail := "connection_" + obs.FailureCode
			if rank, _ := primaryRule(detail); rank < 20 {
				return detail
			}
		}
		return code
	}
	var selected *Finding
	best := 10000
	for i := range r.Findings {
		f := &r.Findings[i]
		rank, _ := primaryRule(classify(f.Code))
		// A failure to reach media explains many downstream symptoms. Otherwise
		// prefer actionable errors over warnings; info alone is not an incident.
		switch f.Severity {
		case "error":
		case "warn":
			if rank >= 20 {
				rank += 100
			}
		default:
			rank += 300
		}
		if rank < best {
			selected, best = f, rank
		}
	}
	if f := selected; f != nil && (f.Severity == "error" || f.Severity == "warn") {
		direction := classify(f.Code)
		rank, title := primaryRule(direction)
		primary := &ReportConclusion{State: "problem", Code: f.Code, Title: title, Evidence: f.Message, Next: f.NextCheck}
		// Even an unclassified future rule has an authored, evidence-backed message.
		if rank == fallbackRuleRank && f.Message != "" {
			primary.Title = f.Message
			primary.Evidence = fmt.Sprintf("规则 %s · 采样相对时间 %d–%d ms。", f.Code, f.StartMS, f.EndMS)
		}
		if f.ID != "" {
			primary.FindingIDs = []string{f.ID}
		}
		switch direction {
		case "connection_dns_error":
			primary.Next = "在本次采样设备上核对目标主机的 DNS 解析，再用同一播放地址复测。"
		case "connection_tls_error":
			primary.Next = "核对目标主机名、证书有效期与信任链后复测；不要关闭证书校验。"
		case "connection_rtsp_auth_error":
			primary.Next = "核对设备账号的播放权限以及服务端 DESCRIBE、SETUP 的认证响应。"
		case "connection_connection_refused":
			primary.Next = "先核对目标服务是否监听配置的端口，再从采样设备复测。"
		case "http_status", "connection_http_status":
			switch obs.HTTPStatus {
			case 401, 403:
				primary.Next = "核对本次播放凭据的有效期、权限及服务端返回该状态的请求。"
			case 404:
				primary.Next = "先核对已发布的播放路径与流名，再检查源站是否有相应资源。"
			}
		}
		if primary.Next == "" {
			primary.Next = "打开这条规则的原始依据，核对同一时间段的发送端记录后复测。"
		}
		return primary
	}
	o := obs
	if o.FailureCode != "" || (o.EndReason != "" && o.EndReason != "duration_limit") {
		reason := protocolEndReasonText(r.Manifest.Protocol, o.EndReason)
		if reason == "" {
			reason = "未确认已完成计划采样"
		}
		return &ReportConclusion{Code: "limited_window", State: "limited", Title: "本次采样窗口不完整", Evidence: "采样结束原因：" + reason + "。", Next: "先核对采样结束阶段，延长或重新采样后再判断。"}
	}
	if f := selected; f != nil {
		c := &ReportConclusion{Code: f.Code, State: "limited", Title: "本次记录有一项需要注意的限制或提示", Evidence: f.Message, Next: f.NextCheck}
		if f.ID != "" {
			c.FindingIDs = []string{f.ID}
		}
		if c.Next == "" {
			c.Next = "查看本次提示所覆盖的阶段，再决定是否需要补采。"
		}
		return c
	}
	proof := ""
	switch r.Manifest.Protocol {
	case ProtocolRTSP, ProtocolRTSPS:
		if r.RTSP != nil && r.RTSP.RTPPackets > 0 {
			proof = fmt.Sprintf("收到 %d 个 RTP 包。", r.RTSP.RTPPackets)
		}
	case ProtocolWHEP:
		if r.WHEP != nil && r.WHEP.TotalPackets > 0 {
			proof = fmt.Sprintf("收到 %d 个 RTP 包。", r.WHEP.TotalPackets)
		}
	case ProtocolDASH:
		if r.DASH != nil && r.DASH.SegmentsCaptured > 0 {
			proof = fmt.Sprintf("采到 %d 个媒体分片。", r.DASH.SegmentsCaptured)
		}
	case ProtocolHTTPTS, ProtocolUDPTS, ProtocolRTPTS:
		if r.MPEGTS != nil && r.MPEGTS.Packets > 0 {
			proof = fmt.Sprintf("识别到 %d 个 MPEG-TS 包。", r.MPEGTS.Packets)
		}
	case ProtocolHTTPFLV, ProtocolRTMP:
		if r.Metrics.VideoFrames+r.Metrics.AudioFrames > 0 {
			proof = fmt.Sprintf("记录到 %d 个视频帧、%d 个音频帧。", r.Metrics.VideoFrames, r.Metrics.AudioFrames)
		}
	}
	if proof == "" || o.ElapsedMS <= 0 || o.EndReason == "" {
		return &ReportConclusion{Code: "insufficient", State: "limited", Title: "当前证据不足以判断媒体接收", Evidence: "没有同时取得可确认的媒体计数和完整观察窗口。", Next: "确认发送端正有媒体输出，在问题发生时重新采样。"}
	}
	return &ReportConclusion{Code: "received", State: "observed", Title: "本次窗口已收到媒体，未触发规则异常", Evidence: fmt.Sprintf("%.2f 秒内，%s", float64(o.ElapsedMS)/1000, proof), Next: "若实际播放仍有异常，请在故障时段补采播放器轨迹；收到媒体不等于已经正常播放。"}
}

const fallbackRuleRank = 60

// Lower number wins within a severity class. Codes below 20 are prerequisites,
// not assertions that the downstream symptom was caused by the upstream one.
func primaryRule(code string) (int, string) {
	switch code {
	case "whep_signaling_failed":
		return 1, "WHEP 信令没有完成"
	case "whep_ice_failed":
		return 2, "WebRTC 的 ICE 连接未建立"
	case "whep_dtls_failed":
		return 3, "WebRTC 的 DTLS 握手未完成"
	case "dash_manifest_error":
		return 2, "DASH 播放清单未能取得"
	case "dash_manifest_parse_error":
		return 3, "DASH 播放清单无法解析"
	case "dash_no_representations":
		return 4, "清单中没有可用的 DASH 表示"
	case "connection_dns_error":
		return 1, "目标主机未能解析"
	case "connection_tls_error":
		return 1, "TLS 握手未完成"
	case "connection_rtsp_auth_error":
		return 1, "RTSP 认证未通过"
	case "connection_connection_refused":
		return 1, "目标连接被拒绝"
	case "connection_rtsp_status":
		return 2, "RTSP 控制请求返回失败状态"
	case "connection_rtsp_transport_error":
		return 2, "RTSP 媒体传输协商未完成"
	case "connection_timeout", "connection_network_error", "connection_redirect_error", "connection_body_error", "connection_udp_bind_error", "connection_udp_read_error":
		return 7, "采样连接阶段未完成"
	case "connection_rtmp_error":
		return 7, "RTMP 连接或播放协商未完成"
	case "http_status", "connection_http_status":
		return 3, "播放请求返回异常 HTTP 状态"
	case "rtsp_redirect_stopped":
		return 3, "RTSP 在重定向处停止"
	case "rtsp_capture_failed", "rtsp_error":
		return 8, "RTSP 采集阶段未完成"
	case "rtmp_error":
		return 8, "RTMP 读取或协商未完成"
	case "request_error", "udp_bind_error", "udp_read_error":
		return 8, "接收请求或监听未完成"
	case "invalid_flv", "truncated_tag":
		return 10, "接收数据不构成完整的 FLV 封装"
	case "dash_segment_http_error":
		return 12, "清单中的 DASH 分片未全部取得"
	case "rtsp_udp_no_rtp":
		return 15, "PLAY 后没有收到协商的 UDP RTP 媒体"
	case "rtsp_no_rtp", "whep_no_media":
		return 16, "窗口内没有收到可识别的 RTP 媒体"
	case "no_media", "ts_no_media":
		return 18, "窗口内没有识别到完整媒体"
	case "player_error", "player_stall", "player_webrtc_freeze":
		return 20, "本机播放器已记录播放异常"
	case "rtsp_sequence_gap", "rtp_sequence_gap", "whep_rtp_packet_loss":
		return 23, "接收点观测到 RTP 序号缺口"
	case "ts_sync_loss", "ts_transport_error", "ts_malformed_packet":
		return 22, "MPEG-TS 传输包结构或完整性异常"
	case "ts_continuity_error":
		return 23, "MPEG-TS 连续计数出现异常"
	case "ts_pat_missing", "ts_pmt_missing":
		return 24, "采样中缺少可用的节目信令"
	case "rtsp_receive_gap", "whep_media_stopped", "audio_arrival_gap", "video_arrival_gap", "audio_tail_gap", "video_tail_gap":
		return 25, "媒体到达出现空档"
	case "rtsp_sender_clock_step", "ts_dts_backwards", "ts_program_clock_drift", "ts_pcr_backwards", "ts_pcr_gap", "audio_dts_backwards", "video_dts_backwards", "audio_dts_gap", "video_dts_gap", "dash_timeline_gap":
		return 27, "媒体时间线出现不连续"
	case "whep_pli_no_response", "no_video_keyframe", "long_gop":
		return 30, "先核对视频关键帧的到达与间隔"
	case "player_slow_first_screen", "slow_first_video", "whep_keyframe_slow":
		return 32, "本次起播或首媒体到达偏慢"
	case "dash_slow_segment":
		return 33, "DASH 分片下载时间超过媒体时长"
	default:
		return fallbackRuleRank, "先核对这条采样规则记录"
	}
}
