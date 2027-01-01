package main

import (
	"encoding/json"
	"strings"
)

// splitCookieRecords splits pasted cookie content into multiple account
// records. Records may be separated by a line containing only "---" or by
// blank lines. A single Cookie-Editor JSON array / single cookie header stays
// one record; content is only split when multiple blocks contain cookies.
func splitCookieRecords(content string) []string {
	raw := strings.TrimSpace(strings.TrimPrefix(content, "\ufeff"))
	if raw == "" {
		return nil
	}
	// Whole-content JSON cookie array/object is one account.
	if strings.HasPrefix(raw, "[") || strings.HasPrefix(raw, "{") {
		if json.Valid([]byte(raw)) {
			// A JSON array of per-account records (objects containing cookie/cookies)
			// can still be imported as a batch.
			if recs := splitJSONCookieRecords(raw); len(recs) > 1 {
				return recs
			}
			return []string{raw}
		}
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var blocks [][]string
	var cur []string
	flush := func() {
		if len(cur) == 0 {
			return
		}
		body := strings.TrimSpace(strings.Join(cur, "\n"))
		cur = nil
		if body == "" {
			return
		}
		// Keep a Netscape cookie block together even though it may contain
		// comment/blank lines; blank separator only splits non-Netscape blocks.
		blocks = append(blocks, []string{body})
	}
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "---" || t == "—" || t == "===" {
			flush()
			continue
		}
		if t == "" && len(cur) > 0 {
			// blank line terminates a cookie header block unless it looks like
			// part of a Netscape cookies.txt export.
			joined := strings.Join(cur, "\n")
			if !strings.Contains(joined, "\t") {
				flush()
				continue
			}
		}
		cur = append(cur, line)
	}
	flush()

	var out []string
	for _, b := range blocks {
		body := strings.TrimSpace(strings.Join(b, "\n"))
		if body == "" {
			continue
		}
		low := strings.ToLower(body)
		hasCookie := strings.Contains(low, "sessdata=") || strings.Contains(low, "\tsessdata\t") ||
			strings.Contains(low, "dedeuserid=") || strings.Contains(low, "bili_jct=") ||
			(strings.HasPrefix(body, "{") && strings.Contains(low, "sessdata"))
		if hasCookie || len(blocks) == 1 {
			out = append(out, body)
		}
	}
	if len(out) == 0 {
		return []string{raw}
	}
	return out
}

// splitJSONCookieRecords handles a JSON array whose elements are per-account
// records like {"name":"账号1","cookies":[...]} or {"cookie":"SESSDATA=..."}.
func splitJSONCookieRecords(raw string) []string {
	var arr []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &arr); err != nil || len(arr) < 2 {
		return nil
	}
	var out []string
	for _, elem := range arr {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(elem, &obj); err != nil {
			return nil
		}
		// Cookie-Editor format: [{"name":"SESSDATA","value":"..."}, ...] is one account.
		if _, hasName := obj["name"]; hasName {
			if _, hasValue := obj["value"]; hasValue {
				return nil
			}
		}
		out = append(out, string(elem))
	}
	return out
}
