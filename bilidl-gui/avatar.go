package main

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxAvatarBytes = 8 << 20
	avatarCacheTTL = 12 * time.Hour
)

type avatarCacheEntry struct {
	data        []byte
	contentType string
	fetched     time.Time
}

var (
	avatarCache      sync.Map // 规范化后的头像 URL -> avatarCacheEntry
	avatarHTTPClient = &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return errors.New("头像重定向过多")
			}
			if _, err := normalizeAvatarURL(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}
)

func isBilibiliAvatarHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	return host == "hdslb.com" || strings.HasSuffix(host, ".hdslb.com") ||
		host == "bilibili.com" || strings.HasSuffix(host, ".bilibili.com")
}

// normalizeAvatarURL 只允许 B 站头像/图床域名，防止本地代理被用作任意 SSRF。
func normalizeAvatarURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("缺少头像地址")
	}
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", errors.New("头像地址无效")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("头像地址仅支持 http/https")
	}
	if u.User != nil {
		return "", errors.New("头像地址无效")
	}
	if !isBilibiliAvatarHost(u.Hostname()) {
		return "", errors.New("仅允许获取 B 站头像域名的图片")
	}
	// B 站图床均支持 HTTPS，统一升级避免混合内容。
	u.Scheme = "https"
	u.Fragment = ""
	return u.String(), nil
}

// handleAvatar 由 GUI 本地服务端代理拉取 B 站头像，避免前端跨域/防盗链问题，
// 同时不会向 B 站图床发送用户的 Cookie。
func (s *Server) handleAvatar(w http.ResponseWriter, r *http.Request) {
	target, err := normalizeAvatarURL(r.URL.Query().Get("u"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if v, ok := avatarCache.Load(target); ok {
		if ent, ok := v.(avatarCacheEntry); ok && time.Since(ent.fetched) < avatarCacheTTL {
			serveAvatar(w, ent.contentType, ent.data)
			return
		}
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		http.Error(w, "头像地址无效", http.StatusBadRequest)
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36")
	req.Header.Set("Referer", "https://www.bilibili.com/")
	req.Header.Set("Accept", "image/webp,image/apng,image/png,image/jpeg,image/*;q=0.8")

	resp, err := avatarHTTPClient.Do(req)
	if err != nil {
		http.Error(w, "获取 B 站头像失败", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		http.Error(w, "获取 B 站头像失败", http.StatusBadGateway)
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAvatarBytes+1))
	if err != nil || len(data) == 0 {
		http.Error(w, "获取 B 站头像失败", http.StatusBadGateway)
		return
	}
	if len(data) > maxAvatarBytes {
		http.Error(w, "B 站头像文件过大", http.StatusBadGateway)
		return
	}
	ctype := http.DetectContentType(data)
	if !strings.HasPrefix(ctype, "image/") {
		// 部分新格式（如 AVIF）Go 的嗅探可能识别为 octet-stream，回退信任响应头。
		hdrType := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
		if strings.HasPrefix(hdrType, "image/") {
			ctype = hdrType
		} else {
			http.Error(w, "B 站返回的不是图片", http.StatusBadGateway)
			return
		}
	}
	ent := avatarCacheEntry{data: data, contentType: ctype, fetched: time.Now()}
	avatarCache.Store(target, ent)
	serveAvatar(w, ctype, data)
}

func serveAvatar(w http.ResponseWriter, ctype string, data []byte) {
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
