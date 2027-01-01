package core

import (
	"context"
	"encoding/json"
	"strings"
)

// ---------- Persistent config ----------

// Account is one saved Bilibili login inside the local account pool.
type Account struct {
	ID           string            `json:"id"`
	Name         string            `json:"name,omitempty"`
	Cookies      map[string]string `json:"cookies,omitempty"`
	RefreshToken string            `json:"refresh_token,omitempty"`
	SavedAt      string            `json:"saved_at,omitempty"`
	Disabled     bool              `json:"disabled,omitempty"`
}

// AccountInfo is a safe (cookie-free) view of an account for CLI/UI output.
type AccountInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name,omitempty"`
	Label      string `json:"label"`
	Active     bool   `json:"active"`
	LoggedIn   bool   `json:"logged_in"`
	HasRefresh bool   `json:"has_refresh"`
	SavedAt    string `json:"saved_at,omitempty"`
}

type Config struct {
	Accounts      []Account         `json:"accounts,omitempty"`
	ActiveAccount string            `json:"active_account,omitempty"`
	Cookies       map[string]string `json:"cookies,omitempty"` // legacy mirror of the active account
	RefreshToken  string            `json:"refresh_token,omitempty"`
	SavedAt       string            `json:"saved_at,omitempty"`
}

// ---------- Common API envelope ----------

type APIError struct {
	Code    int
	Message string
	URL     string
}

func (e *APIError) Error() string {
	if e.URL != "" {
		return "Bilibili API 错误 (code=" + itoa(e.Code) + "): " + e.Message + " [" + e.URL + "]"
	}
	return "Bilibili API 错误 (code=" + itoa(e.Code) + "): " + e.Message
}

// ---------- Navigation / login ----------

type NavData struct {
	IsLogin bool    `json:"isLogin"`
	Uname   string  `json:"uname"`
	Mid     int64   `json:"mid"`
	Face    string  `json:"face"`
	Money   float64 `json:"money"`
	// /x/web-interface/nav returns the account level in level_info.current_level.
	// Keep Level as a legacy fallback for responses that only provide "level".
	LevelInfo struct {
		CurrentLevel int `json:"current_level"`
	} `json:"level_info"`
	Level     int `json:"level"`
	VipStatus int `json:"vipStatus"`
	VipType   int `json:"vipType"`
	VipLabel  struct {
		Text string `json:"text"`
	} `json:"vip_label"`
	WbiImg struct {
		ImgURL string `json:"img_url"`
		SubURL string `json:"sub_url"`
	} `json:"wbi_img"`
}

type NavResp struct {
	Code    int     `json:"code"`
	Message string  `json:"message"`
	Data    NavData `json:"data"`
}

type QRGenerateResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		URL       string `json:"url"`
		QRCodeKey string `json:"qrcode_key"`
	} `json:"data"`
}

type QRPollResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		URL          string `json:"url"`
		RefreshToken string `json:"refresh_token"`
		Code         int    `json:"code"`
		Message      string `json:"message"`
	} `json:"data"`
}

type CookieInfoResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Refresh   bool  `json:"refresh"`
		Timestamp int64 `json:"timestamp"`
	} `json:"data"`
}

// ---------- Video info ----------

type ViewData struct {
	Bvid     string `json:"bvid"`
	Aid      int64  `json:"aid"`
	Cid      int64  `json:"cid"`
	Title    string `json:"title"`
	Pic      string `json:"pic"`
	Desc     string `json:"desc"`
	Duration int64  `json:"duration"`
	Pubdate  int64  `json:"pubdate"`
	Videos   int    `json:"videos"`
	Tname    string `json:"tname"`
	Owner    struct {
		Name string `json:"name"`
		Mid  int64  `json:"mid"`
	} `json:"owner"`
	Pages []ViewPage `json:"pages"`
}

type ViewPage struct {
	Cid      int64  `json:"cid"`
	Page     int    `json:"page"`
	Part     string `json:"part"`
	Duration int64  `json:"duration"`
	Vid      string `json:"vid"`
	From     string `json:"from"`
}

type ViewResp struct {
	Code    int      `json:"code"`
	Message string   `json:"message"`
	Data    ViewData `json:"data"`
}

// ---------- PGC (bangumi / movie / series) ----------

type PgcEpisode struct {
	ID        int64  `json:"id"`
	EpID      int64  `json:"ep_id"`
	Aid       int64  `json:"aid"`
	Bvid      string `json:"bvid"`
	Cid       int64  `json:"cid"`
	Title     string `json:"title"`
	LongTitle string `json:"long_title"`
	Cover     string `json:"cover"`
	Duration  int64  `json:"duration"` // milliseconds
	Badge     string `json:"badge"`
	Status    int    `json:"status"`
}

func (e PgcEpisode) GetEpID() int64 {
	if e.EpID != 0 {
		return e.EpID
	}
	return e.ID
}

type PgcSection struct {
	Title    string       `json:"title"`
	Episodes []PgcEpisode `json:"episodes"`
	EpList   []PgcEpisode `json:"ep_list"`
}

type PgcSeason struct {
	SeasonID int64        `json:"season_id"`
	Title    string       `json:"title"`
	Cover    string       `json:"cover"`
	Evaluate string       `json:"evaluate"`
	Type     int          `json:"type"`
	Total    int          `json:"total"`
	Episodes []PgcEpisode `json:"episodes"`
	Section  []PgcSection `json:"section"`
}

type PgcSeasonResp struct {
	Code    int       `json:"code"`
	Message string    `json:"message"`
	Result  PgcSeason `json:"result"`
}

// ---------- Cheese / PUGV (courses) ----------

type CheeseEpisode struct {
	ID       int64  `json:"id"`
	Aid      int64  `json:"aid"`
	Cid      int64  `json:"cid"`
	Title    string `json:"title"`
	Index    int    `json:"index"`
	Page     int    `json:"page"`
	Duration int64  `json:"duration"` // seconds
	Status   int    `json:"status"`   // 1 可观看, 2 不可观看
}

type CheeseSeasonData struct {
	SeasonID int64           `json:"season_id"`
	Title    string          `json:"title"`
	Cover    string          `json:"cover"`
	Episodes []CheeseEpisode `json:"episodes"`
}

type CheeseSeasonResp struct {
	Code    int              `json:"code"`
	Message string           `json:"message"`
	Data    CheeseSeasonData `json:"data"`
}

// ---------- DASH / playurl ----------

type DashStream struct {
	ID           int      `json:"id"`
	BaseURL      string   `json:"base_url"`
	BaseURLAlt   string   `json:"baseUrl"`
	BackupURL    []string `json:"backup_url"`
	BackupURLAlt []string `json:"backupUrl"`
	Bandwidth    int64    `json:"bandwidth"`
	MimeType     string   `json:"mime_type"`
	MimeTypeAlt  string   `json:"mimeType"`
	Codecs       string   `json:"codecs"`
	Width        int      `json:"width"`
	Height       int      `json:"height"`
	FrameRate    string   `json:"frame_rate"`
	FrameRateAlt string   `json:"frameRate"`
	Codecid      int      `json:"codecid"`
	Size         int64    `json:"size"`
}

func (s DashStream) MainURL() string {
	if s.BaseURL != "" {
		return s.BaseURL
	}
	return s.BaseURLAlt
}

func (s DashStream) BackupURLs() []string {
	if len(s.BackupURL) > 0 {
		return s.BackupURL
	}
	return s.BackupURLAlt
}

func (s DashStream) URLs() []string {
	out := make([]string, 0, 1+len(s.BackupURL))
	if u := s.MainURL(); u != "" {
		out = append(out, u)
	}
	for _, u := range s.BackupURLs() {
		if u != "" {
			out = append(out, u)
		}
	}
	return out
}

func (s DashStream) FPS() string {
	if s.FrameRate != "" {
		return s.FrameRate
	}
	return s.FrameRateAlt
}

func (s DashStream) Mime() string {
	if s.MimeType != "" {
		return s.MimeType
	}
	return s.MimeTypeAlt
}

type DolbyInfo struct {
	Type  int          `json:"type"`
	Audio []DashStream `json:"audio"`
}

type FlacInfo struct {
	Display bool       `json:"display"`
	Audio   DashStream `json:"audio"`
}

type DashData struct {
	Duration float64      `json:"duration"`
	Video    []DashStream `json:"video"`
	Audio    []DashStream `json:"audio"`
	Dolby    *DolbyInfo   `json:"dolby"`
	Flac     *FlacInfo    `json:"flac"`
}

type DurlItem struct {
	Order     int      `json:"order"`
	Length    int64    `json:"length"`
	Size      int64    `json:"size"`
	URL       string   `json:"url"`
	BackupURL []string `json:"backup_url"`
}

type SupportFormat struct {
	Quality     int      `json:"quality"`
	Format      string   `json:"format"`
	Description string   `json:"new_description"`
	DisplayDesc string   `json:"display_desc"`
	Superscript string   `json:"superscript"`
	Codecs      []string `json:"codecs"`
}

// PlayData is the shared shape returned by UGC playurl (data),
// PGC v2 playurl (result.video_info), and PUGV playurl (data).
type PlayData struct {
	Quality        int             `json:"quality"`
	Format         string          `json:"format"`
	Timelength     int64           `json:"timelength"` // milliseconds
	AcceptQuality  []int           `json:"accept_quality"`
	AcceptDesc     []string        `json:"accept_description"`
	VideoCodecid   int             `json:"video_codecid"`
	IsPreview      int             `json:"is_preview"`
	IsDRM          bool            `json:"is_drm"`
	HasPaid        bool            `json:"has_paid"`
	Dash           *DashData       `json:"dash"`
	Durl           []DurlItem      `json:"durl"`
	Durls          []DurlItem      `json:"durls"`
	SupportFormats []SupportFormat `json:"support_formats"`
}

func (p *PlayData) SegmentURLs() []DurlItem {
	if len(p.Durl) > 0 {
		return p.Durl
	}
	return p.Durls
}

type UGCPlayResp struct {
	Code    int      `json:"code"`
	Message string   `json:"message"`
	Data    PlayData `json:"data"`
}

type PgcPlayV2Resp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Result  struct {
		VideoInfo      *PlayData       `json:"video_info"`
		Quality        int             `json:"quality"`
		AcceptQuality  []int           `json:"accept_quality"`
		Dash           *DashData       `json:"dash"`
		Durl           []DurlItem      `json:"durl"`
		IsPreview      int             `json:"is_preview"`
		IsDRM          bool            `json:"is_drm"`
		SupportFormats []SupportFormat `json:"support_formats"`
	} `json:"result"`
}

type CheesePlayResp struct {
	Code    int      `json:"code"`
	Message string   `json:"message"`
	Data    PlayData `json:"data"`
}

// ---------- Player v2 / subtitles ----------

type SubtitleItem struct {
	Lan         string `json:"lan"`
	LanDoc      string `json:"lan_doc"`
	SubtitleURL string `json:"subtitle_url"`
	Type        int    `json:"type"`
	AiStatus    int    `json:"ai_status"`
}

type PlayerV2Resp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Subtitle struct {
			Subtitles []SubtitleItem `json:"subtitles"`
		} `json:"subtitle"`
	} `json:"data"`
}

type SubtitleBody struct {
	Body []struct {
		From    float64 `json:"from"`
		To      float64 `json:"to"`
		Content string  `json:"content"`
	} `json:"body"`
}

// ---------- Live ----------

type LiveRoomInfo struct {
	RoomID     int64  `json:"room_id"`
	ShortID    int64  `json:"short_id"`
	UID        int64  `json:"uid"`
	Title      string `json:"title"`
	LiveStatus int    `json:"live_status"` // 0 未开播, 1 直播中, 2 轮播
	LiveTime   string `json:"live_time"`
	AreaName   string `json:"area_name"`
	ParentArea string `json:"parent_area_name"`
	Keyframe   string `json:"keyframe"`
	UserCover  string `json:"user_cover"`
}

type LiveRoomInfoResp struct {
	Code    int          `json:"code"`
	Message string       `json:"message"`
	Data    LiveRoomInfo `json:"data"`
}

type LiveInfoByRoomResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		RoomInfo struct {
			Title      string `json:"title"`
			LiveStatus int    `json:"live_status"`
		} `json:"room_info"`
		AnchorInfo struct {
			BaseInfo struct {
				Uname string `json:"uname"`
			} `json:"base_info"`
		} `json:"anchor_info"`
	} `json:"data"`
}

type LiveURLInfo struct {
	Host      string `json:"host"`
	Extra     string `json:"extra"`
	StreamTTL int    `json:"stream_ttl"`
}

type LiveCodec struct {
	CodecName string        `json:"codec_name"`
	CurrentQN int           `json:"current_qn"`
	AcceptQN  []int         `json:"accept_qn"`
	BaseURL   string        `json:"base_url"`
	URLInfo   []LiveURLInfo `json:"url_info"`
}

type LiveFormat struct {
	FormatName string      `json:"format_name"`
	Codec      []LiveCodec `json:"codec"`
}

type LiveStream struct {
	ProtocolName string       `json:"protocol_name"`
	Format       []LiveFormat `json:"format"`
}

type LiveQNDesc struct {
	Qn   int    `json:"qn"`
	Desc string `json:"desc"`
}

type LivePlayURL struct {
	GQnDesc []LiveQNDesc `json:"g_qn_desc"`
	Stream  []LiveStream `json:"stream"`
}

type LivePlayInfoResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		RoomID      int64 `json:"room_id"`
		LiveStatus  int   `json:"live_status"`
		PlayurlInfo *struct {
			Playurl *LivePlayURL `json:"playurl"`
		} `json:"playurl_info"`
	} `json:"data"`
}

func (c LiveCodec) FullURL(primary bool) string {
	var candidates []LiveURLInfo
	if len(c.URLInfo) == 0 {
		return ""
	}
	if primary {
		candidates = c.URLInfo
	} else {
		candidates = c.URLInfo[1:]
	}
	for _, ui := range candidates {
		if ui.Host == "" && ui.Extra == "" {
			continue
		}
		return ui.Host + c.BaseURL + ui.Extra
	}
	return ""
}

// ---------- Internal task / play structures ----------

type Task struct {
	Kind       string // video | bangumi | cheese | live
	GroupTitle string
	Label      string // P1 / EP01
	PartTitle  string
	Owner      string
	Cover      string
	TotalInSet int
	Meta       map[string]any
	PageURL    string
	Fetch      func(ctx context.Context) (*PlayData, error)
	FetchSubs  func(ctx context.Context) ([]SubtitleItem, error)
	Live       *LiveTask
}

type LiveTask struct {
	RoomID   int64
	ShortID  int64
	UID      int64
	Anchor   string
	Title    string
	Status   int
	LiveTime string
	Area     string
	Cover    string
	PageURL  string
	Meta     map[string]any
}

type Resolved struct {
	Kind  string
	Title string
	Owner string
	Cover string
	Desc  string
	Tasks []*Task
}

// ---------- Meta helper ----------

func marshalJSONPretty(v any) []byte {
	b, _ := json.MarshalIndent(v, "", "  ")
	return b
}

func nonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
