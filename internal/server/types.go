package server

import (
	"encoding/json"
	"time"
)

// Media 是一段已导入素材的元数据。文件本身保存在 data/media/<id>/ 下。
type Media struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Size            int64     `json:"size"`
	Duration        float64   `json:"duration"`
	Width           int       `json:"width"`
	Height          int       `json:"height"`
	FPS             float64   `json:"fps"`
	VideoCodec      string    `json:"videoCodec"`
	AudioCodec      string    `json:"audioCodec"`
	HasAudio        bool      `json:"hasAudio"`
	Channels        int       `json:"channels"`
	SampleRate      int       `json:"sampleRate"`
	Bitrate         int64     `json:"bitrate"`
	Container       string    `json:"container"`
	Rotation        int       `json:"rotation"`
	BrowserPlayable bool      `json:"browserPlayable"`
	FastCopyOK      bool      `json:"fastCopyOk"`
	FastCopyReason  string    `json:"fastCopyReason,omitempty"`
	ProxyStatus     string    `json:"proxyStatus"` // none | processing | ready | failed
	SourceURL       string    `json:"sourceUrl"`
	PreviewURL      string    `json:"previewUrl"`
	PosterURL       string    `json:"posterUrl"`
	CreatedAt       time.Time `json:"createdAt"`

	// 以下字段不写入 state.json，启动时由目录结构恢复。
	FilePath  string `json:"-"`
	ProxyFile string `json:"-"`
}

// Job 表示一个导出任务（粗剪导出或压缩）。
type Job struct {
	ID             string         `json:"id"`
	Type           string         `json:"type"`   // roughcut | compress
	Status         string         `json:"status"` // queued | running | done | failed | canceled
	Stage          string         `json:"stage"`
	Progress       float64        `json:"progress"`
	MediaID        string         `json:"mediaId"`
	MediaName      string         `json:"mediaName"`
	Title          string         `json:"title"`
	Summary        string         `json:"summary"`
	OutputName     string         `json:"outputName"`
	OutputSize     int64          `json:"outputSize"`
	OutputDuration float64        `json:"outputDuration"`
	OutputWidth    int            `json:"outputWidth"`
	OutputHeight   int            `json:"outputHeight"`
	OutputCodec    string         `json:"outputCodec"`
	Error          string         `json:"error,omitempty"`
	Speed          string         `json:"speed,omitempty"`
	ETA            float64        `json:"eta,omitempty"`
	Pass           int            `json:"pass"`
	TotalPasses    int            `json:"totalPasses"`
	CreatedAt      time.Time      `json:"createdAt"`
	StartedAt      *time.Time     `json:"startedAt,omitempty"`
	FinishedAt     *time.Time     `json:"finishedAt,omitempty"`
	Params         map[string]any `json:"params,omitempty"`

	Request json.RawMessage `json:"-"`
}

type Segment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

type RoughCutRequest struct {
	MediaID  string    `json:"mediaId"`
	Segments []Segment `json:"segments"`
	Mode     string    `json:"mode"`    // precise | fast
	Quality  string    `json:"quality"` // high | balanced | small
}

type CompressRequest struct {
	MediaID      string  `json:"mediaId"`
	Method       string  `json:"method"` // size | quality
	TargetMB     float64 `json:"targetMB"`
	CRF          float64 `json:"crf"`
	Codec        string  `json:"codec"`      // h264 | h265
	Resolution   string  `json:"resolution"` // original | 1080p | 720p | 480p | 360p
	FPS          string  `json:"fps"`        // original | 30 | 25 | 24
	AudioBitrate string  `json:"audioBitrate"`
	AudioEnabled bool    `json:"audioEnabled"`
	Speed        string  `json:"speed"` // veryfast | medium | slow
}

type persistedState struct {
	Version int      `json:"version"`
	Media   []*Media `json:"media"`
	Jobs    []*Job   `json:"jobs"`
}
