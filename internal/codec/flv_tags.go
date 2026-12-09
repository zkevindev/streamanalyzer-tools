// FLV files and RTMP media messages share these tag fields, not their transport state.
package codec

import (
	"fmt"

	"github.com/yutopp/go-flv/tag"
)

func FLVVideoCodec(video *tag.VideoData) (name string, hevc bool, lengthPrefixed bool) {
	if video.IsExHeader {
		switch video.VideoFourCC {
		case tag.FourCCVideoAVC:
			return "h264", false, true
		case tag.FourCCVideoHEVC:
			return "h265", true, true
		default:
			name = VideoCodecName(video.VideoFourCC.String())
			if name == "" {
				name = video.VideoFourCC.String()
			}
			return name, false, false
		}
	}
	switch video.CodecID {
	case tag.CodecIDAVC:
		return "h264", false, true
	case tag.CodecIDHEVC:
		return "h265", true, true
	case tag.CodecIDJPEG:
		return "mjpeg", false, false
	case tag.CodecIDSorensonH263:
		return "h263", false, false
	case tag.CodecIDOn2VP6, tag.CodecIDOn2VP6WithAlphaChannel:
		return "vp6", false, false
	case tag.CodecIDScreenVideo, tag.CodecIDScreenVideoVersion2:
		return "screenvideo", false, false
	default:
		if video.CodecID == 0 {
			return "", false, false
		}
		return fmt.Sprintf("video:%d", video.CodecID), false, false
	}
}

func FLVAudioCodec(audio *tag.AudioData) string {
	if audio.IsExHeader {
		if name := AudioCodecName(audio.AudioFourCC.String()); name != "" {
			if name == "mpeg4-audio" {
				return "aac"
			}
			return name
		}
		if audio.AudioFourCC != 0 {
			return audio.AudioFourCC.String()
		}
		return ""
	}
	switch audio.SoundFormat {
	case tag.SoundFormatAAC:
		return "aac"
	case tag.SoundFormatMP3, tag.SoundFormatMP3_8kHz:
		return "mp3"
	case tag.SoundFormatSpeex:
		return "speex"
	case tag.SoundFormatNellymoser, tag.SoundFormatNellymoser16kHzMono, tag.SoundFormatNellymoser8kHzMono:
		return "nellymoser"
	case tag.SoundFormatG711ALawLogarithmicPCM:
		return "g711-alaw"
	case tag.SoundFormatG711muLawLogarithmicPCM:
		return "g711-mulaw"
	case tag.SoundFormatLinearPCMPlatformEndian, tag.SoundFormatLinearPCMLittleEndian:
		return "pcm"
	case tag.SoundFormatADPCM:
		return "adpcm"
	default:
		return ""
	}
}

func FLVSoundLayout(audio *tag.AudioData) (rate int, channels int) {
	switch audio.SoundRate {
	case tag.SoundRate5_5kHz:
		rate = 5512
	case tag.SoundRate11kHz:
		rate = 11025
	case tag.SoundRate22kHz:
		rate = 22050
	case tag.SoundRate44kHz:
		rate = 44100
	}
	channels = 1
	if audio.SoundType == tag.SoundTypeStereo {
		channels = 2
	}
	return rate, channels
}

func FLVVideoCoded(video *tag.VideoData) bool {
	if video.IsExHeader {
		return video.VideoPacketType == tag.VideoPacketTypeCodedFrames || video.VideoPacketType == tag.VideoPacketTypeCodedFramesX
	}
	return video.AVCPacketType == tag.AVCPacketTypeNALU
}

func FLVVideoSequence(video *tag.VideoData) bool {
	if video.IsExHeader {
		return video.VideoPacketType == tag.VideoPacketTypeSequenceStart
	}
	return video.AVCPacketType == tag.AVCPacketTypeSequenceHeader
}

func FLVAudioCoded(audio *tag.AudioData) bool {
	if audio.IsExHeader {
		return audio.AudioPacketType == tag.AudioPacketTypeCodedFrames
	}
	return audio.AACPacketType == tag.AACPacketTypeRaw
}

func FLVAudioSequence(audio *tag.AudioData) bool {
	if audio.IsExHeader {
		return audio.AudioPacketType == tag.AudioPacketTypeSequenceStart
	}
	return audio.AACPacketType == tag.AACPacketTypeSequenceHeader
}
