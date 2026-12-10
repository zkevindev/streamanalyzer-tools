package diagnostic

// ThroughputSplit is a presentation of the existing throughput/1 byte buckets,
// not a new measurement. Keep it out of Report, report.json and archive validation.
type ThroughputSplit struct {
	First          string `json:"first"`
	Second         string `json:"second"`
	FirstObserved  bool   `json:"first_observed"`
	SecondObserved bool   `json:"second_observed"`
	Missing        string `json:"missing"`
	Note           string `json:"note"`
}

func throughputSplit(report Report) *ThroughputSplit {
	if report.Throughput == nil {
		return nil
	}
	s := &ThroughputSplit{Missing: "未采到"}
	switch report.Manifest.Protocol {
	case ProtocolHLS:
		s.First, s.Second = "主分片", "独立音频分片"
		s.Missing = "未单独采到"
		s.Note = "按独立采集连接保存的分片字节归类。主分片可能复用音视频；没有独立音频分片不代表静音。不是浏览器 ABR 估算或编码器码率。"
	case ProtocolDASH:
		s.First, s.Second = "非音频表示分片", "音频表示分片"
		s.Note = "按清单表示类型归类，非音频桶不等于已解码的视频净载荷。"
	case ProtocolHTTPFLV, ProtocolRTMP, ProtocolRTSP, ProtocolRTSPS, ProtocolWHEP:
		s.First, s.Second = "视频", "音频"
		s.Note = "只显示本次有记录的分类；数值是采集窗口中的字节速率，不等于编码器码率。"
	default:
		s.Note = "本次按整体载荷统计，未按音视频拆分；不能把未测分量当成零码率。"
		return s
	}
	for _, p := range report.Throughput.Samples {
		s.FirstObserved = s.FirstObserved || p.VideoBytes > 0
		s.SecondObserved = s.SecondObserved || p.AudioBytes > 0
	}
	return s
}
