package main

import (
	"net/url"
	"regexp"
	"strings"
)

var (
	reTextURL      = regexp.MustCompile(`https?://[^\s"'<>，。；、）)】]+`)
	reBareBV       = regexp.MustCompile(`(?i)\b(BV[0-9A-Za-z]{10})\b`)
	reBareAV       = regexp.MustCompile(`(?i)\b(av\d+)\b`)
	reBareEP       = regexp.MustCompile(`(?i)\b(ep\d+)\b`)
	reBareSS       = regexp.MustCompile(`(?i)\b(ss\d+)\b`)
	reBareCheese   = regexp.MustCompile(`(?i)\b(cheese:(?:ep|ss)\d+)\b`)
	reDirectPrefix = regexp.MustCompile(`(?i)^(?:up|space|fav|favlist|season|live):[0-9:A-Za-z_-]+$`)
)

func isBilibiliHostText(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "bilibili.com" || strings.HasSuffix(host, ".bilibili.com") {
		return true
	}
	for _, h := range []string{"b23.tv", "bili2233.cn", "bili22.cn", "bili33.cn"} {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

func trimLinkPunct(s string) string {
	return strings.TrimRight(s, ".,;:!?)]}，。；：！？）】”’'\"")
}

// extractBilibiliTargets extracts Bilibili links / IDs from arbitrary text such
// as a copied share message ("【标题】 https://b23.tv/xxx ...") or several
// whitespace-separated targets. Order is preserved and duplicates removed.
func extractBilibiliTargets(text string) []string {
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if text == "" {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		key := strings.ToLower(v)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, v)
	}

	var allURLs []string
	for _, m := range reTextURL.FindAllString(text, -1) {
		u := trimLinkPunct(m)
		if isBilibiliHostText(u) {
			allURLs = append(allURLs, u)
		}
	}
	joinedURLs := strings.ToLower(strings.Join(allURLs, " "))

	for _, tok := range strings.Fields(text) {
		if urls := reTextURL.FindAllString(tok, -1); len(urls) > 0 {
			for _, m := range urls {
				u := trimLinkPunct(m)
				if isBilibiliHostText(u) {
					add(u)
				}
			}
			continue
		}
		clean := strings.Trim(tok, "\"'，。；、）】)([")
		if clean == "" {
			continue
		}
		if reDirectPrefix.MatchString(clean) {
			add(clean)
			continue
		}
		if m := reBareBV.FindString(clean); m != "" {
			id := "BV" + m[2:]
			if !strings.Contains(joinedURLs, strings.ToLower(id)) {
				add(id)
			}
			continue
		}
		matched := false
		for _, re := range []*regexp.Regexp{reBareAV, reBareEP, reBareSS} {
			if m := re.FindString(clean); m != "" {
				id := strings.ToLower(m)
				if !strings.Contains(joinedURLs, id) {
					add(id)
				}
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		if m := reBareCheese.FindString(clean); m != "" {
			add(strings.ToLower(m))
		}
	}
	if len(out) == 0 && reDigitsOnly.MatchString(text) {
		add(text)
	}
	return out
}
