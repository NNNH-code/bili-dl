package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type ResolveOptions struct {
	All          bool
	PartSpec     string
	IncludeExtra bool
	// CollectionAll makes UP 主投稿 / 收藏夹 targets resolve all entries by default.
	CollectionAll bool
}

type inputTarget struct {
	Kind          string // video | bangumi | cheese | live | up | fav | season
	SubKind       string // ep | ss etc.
	ID            string // bvid / aid / numeric / UP mid / favorite id / season id
	OwnerID       string // UP mid for season (合集) links
	PreferredEp   int64
	PreferredPage int
}

var (
	reBV            = regexp.MustCompile(`(?i)^(bv[0-9a-z]{10})$`)
	reAV            = regexp.MustCompile(`(?i)^av(\d+)$`)
	reEP            = regexp.MustCompile(`(?i)^ep(\d+)$`)
	reSS            = regexp.MustCompile(`(?i)^ss(\d+)$`)
	reDigits        = regexp.MustCompile(`^\d+$`)
	reVideoPath     = regexp.MustCompile(`/video/(BV[0-9A-Za-z]+|av\d+)`)
	rePgcPath       = regexp.MustCompile(`/bangumi/play/(ep|ss)(\d+)`)
	reCheesePath    = regexp.MustCompile(`/cheese/play/(ep|ss)(\d+)`)
	reSpaceUp       = regexp.MustCompile(`^/(\d+)(?:/(?:video|upload/video))?/?$`)
	reSpaceFav      = regexp.MustCompile(`^/(\d+)/favlist/?$`)
	reSpaceSeason   = regexp.MustCompile(`^/(\d+)/lists/(\d+)/?$`)
	reSpaceCollPage = regexp.MustCompile(`^/(\d+)/channel/collectiondetail/?$`)
	reMedialist     = regexp.MustCompile(`^/(?:medialist/detail/|list/)ml(\d+)/?$`)
	reShareURL      = regexp.MustCompile(`https?://[^\s"'<>，。；、）)】]+`)
	reShareBV       = regexp.MustCompile(`(?i)\b(BV[0-9A-Za-z]{10})\b`)
	reShareAV       = regexp.MustCompile(`(?i)\b(av\d+)\b`)
	reShareEP       = regexp.MustCompile(`(?i)\b(ep\d+)\b`)
	reShareSS       = regexp.MustCompile(`(?i)\b(ss\d+)\b`)
)

// extractSharedTarget pulls a link or video ID out of a Bilibili share text
// such as "【标题】 https://b23.tv/xxxx" or "【标题】BV1xx...".
func extractSharedTarget(input string) string {
	raw := strings.TrimSpace(input)
	if raw == "" {
		return raw
	}
	lower := strings.ToLower(raw)
	for _, p := range []string{"bv", "av", "ep", "ss", "cheese:", "live:", "bangumi:", "video:", "up:", "space:", "fav:", "favlist:", "season:"} {
		if strings.HasPrefix(lower, p) {
			return raw
		}
	}
	if m := reShareURL.FindString(raw); m != "" {
		return strings.TrimRight(m, ".,;，。；！？!?")
	}
	if m := reShareBV.FindStringSubmatch(raw); m != nil {
		return "BV" + m[1][2:]
	}
	if m := reShareAV.FindStringSubmatch(raw); m != nil {
		return "av" + m[1][2:]
	}
	if m := reShareEP.FindStringSubmatch(raw); m != nil {
		return strings.ToLower(m[1])
	}
	if m := reShareSS.FindStringSubmatch(raw); m != nil {
		return strings.ToLower(m[1])
	}
	return raw
}

func parseInput(ctx context.Context, cl *Client, input string) (inputTarget, error) {
	raw := extractSharedTarget(strings.TrimSpace(input))
	if raw == "" {
		return inputTarget{}, errors.New("请输入视频链接、BV号/av号、UP主空间/投稿链接、收藏夹链接或直播间号")
	}
	// Direct ID forms.
	if m := reBV.FindStringSubmatch(raw); m != nil {
		return inputTarget{Kind: "video", ID: "BV" + m[1][2:]}, nil
	}
	if m := reAV.FindStringSubmatch(raw); m != nil {
		return inputTarget{Kind: "video", ID: "av" + m[1]}, nil
	}
	if reDigits.MatchString(raw) {
		return inputTarget{Kind: "live", ID: raw}, nil
	}
	if m := reEP.FindStringSubmatch(raw); m != nil {
		id, _ := strconv.ParseInt(m[1], 10, 64)
		return inputTarget{Kind: "bangumi", SubKind: "ep", ID: m[1], PreferredEp: id}, nil
	}
	if m := reSS.FindStringSubmatch(raw); m != nil {
		return inputTarget{Kind: "bangumi", SubKind: "ss", ID: m[1]}, nil
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "cheese:") {
		rest := raw[len("cheese:"):]
		return parseCheeseBare(rest)
	}
	if strings.HasPrefix(lower, "live:") {
		rest := strings.TrimSpace(raw[len("live:"):])
		if !reDigits.MatchString(rest) {
			return inputTarget{}, errors.New("live: 后面应为直播间号")
		}
		return inputTarget{Kind: "live", ID: rest}, nil
	}
	if strings.HasPrefix(lower, "bangumi:") || strings.HasPrefix(lower, "video:") {
		return parseInput(ctx, cl, raw[strings.Index(raw, ":")+1:])
	}
	if strings.HasPrefix(lower, "up:") || strings.HasPrefix(lower, "space:") {
		id := strings.TrimSpace(raw[strings.Index(raw, ":")+1:])
		if !reDigits.MatchString(id) {
			return inputTarget{}, errors.New("up: / space: 后面应为 UP 主 UID")
		}
		return inputTarget{Kind: "up", ID: id}, nil
	}
	if strings.HasPrefix(lower, "fav:") || strings.HasPrefix(lower, "favlist:") {
		id := strings.TrimSpace(raw[strings.Index(raw, ":")+1:])
		if !reDigits.MatchString(id) {
			return inputTarget{}, errors.New("fav: / favlist: 后面应为收藏夹 ID")
		}
		return inputTarget{Kind: "fav", ID: id}, nil
	}
	if strings.HasPrefix(lower, "season:") {
		parts := strings.Split(strings.TrimSpace(raw[len("season:"):]), ":")
		if len(parts) != 2 || !reDigits.MatchString(parts[0]) || !reDigits.MatchString(parts[1]) {
			return inputTarget{}, errors.New("合集请使用 season:<UP UID>:<合集 ID> 或合集页面链接")
		}
		return inputTarget{Kind: "season", OwnerID: parts[0], ID: parts[1]}, nil
	}

	// Bare domain shorthand like b23.tv/xxxx or www.bilibili.com/video/...
	if !strings.Contains(raw, "://") {
		lower := strings.ToLower(raw)
		hostPart := lower
		if i := strings.IndexByte(hostPart, '/'); i >= 0 {
			hostPart = hostPart[:i]
		}
		hostPart = strings.TrimSuffix(hostPart, ".")
		if isShortURLHost(hostPart) || isBilibiliHost(hostPart) {
			raw = "https://" + raw
		} else {
			return inputTarget{}, fmt.Errorf("无法识别的输入: %q", input)
		}
	} else if strings.HasPrefix(strings.ToLower(raw), "http://") {
		raw = "https://" + raw[len("http://"):]
	}

	u, err := url.Parse(raw)
	if err != nil {
		return inputTarget{}, fmt.Errorf("无法解析链接: %w", err)
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if isShortURLHost(host) {
		final, err := resolveShortURL(ctx, cl, raw)
		if err != nil {
			return inputTarget{}, fmt.Errorf("解析短链接失败: %w", err)
		}
		u, err = url.Parse(final)
		if err != nil {
			return inputTarget{}, fmt.Errorf("短链接跳转地址无法解析: %w", err)
		}
		host = strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
		raw = final
	}
	if u.User != nil || !isBilibiliHost(host) {
		return inputTarget{}, fmt.Errorf("不支持的站点: %s（仅支持 bilibili.com / b23.tv / live.bilibili.com）", host)
	}

	q := u.Query()
	pPath := u.Path

	if strings.HasPrefix(host, "live.") {
		m := regexp.MustCompile(`/(?:blanc/|h5/)?(\d+)`).FindStringSubmatch(pPath)
		if m == nil {
			return inputTarget{}, fmt.Errorf("无法从链接中识别直播间号: %s", raw)
		}
		return inputTarget{Kind: "live", ID: m[1]}, nil
	}
	if host == "space.bilibili.com" {
		if m := reSpaceSeason.FindStringSubmatch(pPath); m != nil {
			return inputTarget{Kind: "season", OwnerID: m[1], ID: m[2]}, nil
		}
		if m := reSpaceCollPage.FindStringSubmatch(pPath); m != nil {
			sid := strings.TrimSpace(q.Get("sid"))
			if !reDigits.MatchString(sid) {
				return inputTarget{}, errors.New("合集链接缺少有效的 sid 参数")
			}
			return inputTarget{Kind: "season", OwnerID: m[1], ID: sid}, nil
		}
		if m := reSpaceFav.FindStringSubmatch(pPath); m != nil {
			fid := strings.TrimSpace(q.Get("fid"))
			if !reDigits.MatchString(fid) {
				return inputTarget{}, errors.New("收藏夹链接缺少有效的 fid 参数")
			}
			return inputTarget{Kind: "fav", ID: fid}, nil
		}
		if m := reSpaceUp.FindStringSubmatch(pPath); m != nil {
			return inputTarget{Kind: "up", ID: m[1]}, nil
		}
		return inputTarget{}, fmt.Errorf("暂不支持该 UP 主空间页面: %s（支持空间主页、/video、/upload/video 和 /favlist?fid=...）", raw)
	}
	if m := reMedialist.FindStringSubmatch(pPath); m != nil {
		return inputTarget{Kind: "fav", ID: m[1]}, nil
	}

	if m := reVideoPath.FindStringSubmatch(pPath); m != nil {
		id := m[1]
		if strings.HasPrefix(strings.ToLower(id), "bv") {
			id = "BV" + id[2:]
		} else {
			id = "av" + strings.TrimPrefix(strings.ToLower(id), "av")
		}
		t := inputTarget{Kind: "video", ID: id}
		if p := q.Get("p"); p != "" {
			if n, err := strconv.Atoi(p); err == nil && n > 0 {
				t.PreferredPage = n
			}
		}
		return t, nil
	}
	if m := rePgcPath.FindStringSubmatch(pPath); m != nil {
		sub := strings.ToLower(m[1])
		t := inputTarget{Kind: "bangumi", SubKind: sub, ID: m[2]}
		if sub == "ep" {
			t.PreferredEp, _ = strconv.ParseInt(m[2], 10, 64)
		} else if e := q.Get("ep_id"); e != "" {
			if n, err := strconv.ParseInt(e, 10, 64); err == nil {
				t.PreferredEp = n
			}
		}
		return t, nil
	}
	if m := reCheesePath.FindStringSubmatch(pPath); m != nil {
		sub := strings.ToLower(m[1])
		t := inputTarget{Kind: "cheese", SubKind: sub, ID: m[2]}
		if sub == "ep" {
			t.PreferredEp, _ = strconv.ParseInt(m[2], 10, 64)
		} else if e := q.Get("ep_id"); e != "" {
			if n, err := strconv.ParseInt(e, 10, 64); err == nil {
				t.PreferredEp = n
			}
		}
		return t, nil
	}
	return inputTarget{}, fmt.Errorf("暂不支持该 B 站页面类型: %s（支持 /video/、/bangumi/play/、/cheese/play/、space.bilibili.com/<UID>、收藏夹、合集、live.bilibili.com/<房间号>）", raw)
}

func parseCheeseBare(rest string) (inputTarget, error) {
	rest = strings.TrimSpace(rest)
	lower := strings.ToLower(rest)
	if strings.HasPrefix(lower, "ep") {
		id := rest[2:]
		if !reDigits.MatchString(id) {
			return inputTarget{}, errors.New("cheese:ep 后应为课程单集 ID")
		}
		n, _ := strconv.ParseInt(id, 10, 64)
		return inputTarget{Kind: "cheese", SubKind: "ep", ID: id, PreferredEp: n}, nil
	}
	if strings.HasPrefix(lower, "ss") {
		id := rest[2:]
		if !reDigits.MatchString(id) {
			return inputTarget{}, errors.New("cheese:ss 后应为课程 ID")
		}
		return inputTarget{Kind: "cheese", SubKind: "ss", ID: id}, nil
	}
	if reDigits.MatchString(rest) {
		return inputTarget{Kind: "cheese", SubKind: "ss", ID: rest}, nil
	}
	return inputTarget{}, errors.New("cheese: 后面应为 ss<课程ID> 或 ep<单集ID>")
}

func isHostOrSubdomain(host, root string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	root = strings.ToLower(root)
	return h == root || strings.HasSuffix(h, "."+root)
}

func isBilibiliHost(host string) bool {
	return isHostOrSubdomain(host, "bilibili.com")
}

func isShortURLHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	return h == "b23.tv" || strings.HasSuffix(h, ".b23.tv") ||
		h == "bili2233.cn" || strings.HasSuffix(h, ".bili2233.cn") ||
		h == "bili22.cn" || strings.HasSuffix(h, ".bili22.cn")
}

func isAllowedShortHop(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return false
	}
	h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	return isShortURLHost(h) || isBilibiliHost(h)
}

func resolveShortURL(ctx context.Context, cl *Client, raw string) (string, error) {
	hc := &http.Client{
		Transport: cl.http.Transport,
		Timeout:   15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	cur := raw
	const maxHops = 4
	for i := 0; i <= maxHops; i++ {
		cu, err := url.Parse(cur)
		if err != nil || !isAllowedShortHop(cu) {
			return "", fmt.Errorf("短链接跳转到了不允许的地址: %s", cur)
		}
		if isBilibiliHost(cu.Hostname()) && i > 0 {
			return cu.String(), nil
		}
		req, err := http.NewRequestWithContext(ctx, "GET", cur, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", cl.ua)
		req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*")
		resp, err := hc.Do(req)
		if err != nil {
			return "", err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		loc := resp.Header.Get("Location")
		if resp.StatusCode >= 300 && resp.StatusCode < 400 && loc != "" {
			next, err := cu.Parse(loc)
			if err != nil {
				return "", err
			}
			if !isAllowedShortHop(next) {
				return "", fmt.Errorf("短链接重定向到不允许的地址: %s", next.String())
			}
			cur = next.String()
			continue
		}
		if isBilibiliHost(cu.Hostname()) {
			return cur, nil
		}
		return "", fmt.Errorf("短链接未跳转到 B 站页面（HTTP %d）", resp.StatusCode)
	}
	return "", errors.New("短链接跳转次数过多")
}

func parseIndexSpec(spec string, total int) ([]int, error) {
	spec = strings.TrimSpace(strings.ToLower(spec))
	if spec == "" {
		return nil, nil
	}
	if spec == "all" {
		if total <= 0 {
			return nil, errors.New("没有可选择的项目")
		}
		out := make([]int, total)
		for i := range out {
			out[i] = i + 1
		}
		return out, nil
	}
	seen := map[int]bool{}
	var out []int
	for _, piece := range strings.Split(spec, ",") {
		piece = strings.TrimSpace(piece)
		if piece == "" {
			continue
		}
		if strings.Contains(piece, "-") {
			ab := strings.SplitN(piece, "-", 2)
			start, end := 0, total
			var err error
			if strings.TrimSpace(ab[0]) != "" {
				start, err = strconv.Atoi(strings.TrimSpace(ab[0]))
				if err != nil {
					return nil, fmt.Errorf("无效的选集范围: %q", piece)
				}
			} else {
				start = 1
			}
			if strings.TrimSpace(ab[1]) != "" {
				end, err = strconv.Atoi(strings.TrimSpace(ab[1]))
				if err != nil {
					return nil, fmt.Errorf("无效的选集范围: %q", piece)
				}
			} else {
				end = total
			}
			if start < 1 || end > total || start > end {
				return nil, fmt.Errorf("选集范围超出范围: %q（可选 1-%d）", piece, total)
			}
			for n := start; n <= end; n++ {
				if !seen[n] {
					seen[n] = true
					out = append(out, n)
				}
			}
		} else {
			n, err := strconv.Atoi(piece)
			if err != nil || n < 1 || n > total {
				return nil, fmt.Errorf("无效的选集序号: %q（可选 1-%d）", piece, total)
			}
			if !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	sort.Ints(out)
	return out, nil
}

func chooseSelection(total int, opts ResolveOptions, preferred int, targetID int, subKind, kindLabel string) ([]int, error) {
	if opts.All {
		if opts.PartSpec != "" {
			return nil, errors.New("--all 与 --part 不能同时使用")
		}
		out := make([]int, total)
		for i := range out {
			out[i] = i + 1
		}
		if total == 0 {
			return nil, fmt.Errorf("没有找到可下载的%s", kindLabel)
		}
		return out, nil
	}
	if opts.PartSpec != "" {
		sel, err := parseIndexSpec(opts.PartSpec, total)
		if err != nil {
			return nil, err
		}
		if len(sel) == 0 {
			return nil, fmt.Errorf("--part 未指定有效%s", kindLabel)
		}
		return sel, nil
	}
	if preferred > 0 {
		if preferred < 1 || preferred > total {
			return nil, fmt.Errorf("%s序号超出范围: %d（可选 1-%d）", kindLabel, preferred, total)
		}
		return []int{preferred}, nil
	}
	if targetID > 0 {
		if targetID < 1 || targetID > total {
			return nil, fmt.Errorf("未找到指定的%s", kindLabel)
		}
		return []int{targetID}, nil
	}
	if total == 0 {
		return nil, fmt.Errorf("没有找到可下载的%s", kindLabel)
	}
	return []int{1}, nil
}

func ResolveTarget(ctx context.Context, cl *Client, input string, opts ResolveOptions) (*Resolved, error) {
	t, err := parseInput(ctx, cl, input)
	if err != nil {
		return nil, err
	}
	switch t.Kind {
	case "video":
		return resolveVideo(ctx, cl, t, opts)
	case "bangumi":
		return resolveBangumi(ctx, cl, t, opts)
	case "cheese":
		return resolveCheese(ctx, cl, t, opts)
	case "live":
		return resolveLive(ctx, cl, t)
	case "up":
		return resolveUploader(ctx, cl, t, opts)
	case "fav":
		return resolveFavlist(ctx, cl, t, opts)
	case "season":
		return resolveSeason(ctx, cl, t, opts)
	}
	return nil, fmt.Errorf("未知类型: %s", t.Kind)
}

func resolveVideo(ctx context.Context, cl *Client, t inputTarget, opts ResolveOptions) (*Resolved, error) {
	params := map[string]string{}
	if strings.HasPrefix(t.ID, "BV") {
		params["bvid"] = t.ID
	} else {
		params["aid"] = strings.TrimPrefix(strings.ToLower(t.ID), "av")
	}
	var resp ViewResp
	if err := cl.apiGetJSON(ctx, apiBase+"/x/web-interface/wbi/view", params, apiOpts{WBI: true}, &resp); err != nil {
		return nil, err
	}
	v := resp.Data
	if v.Title == "" {
		return nil, errors.New("视频信息为空，可能视频不存在或已被删除")
	}
	pages := v.Pages
	if len(pages) == 0 {
		pages = []ViewPage{{Cid: v.Cid, Page: 1, Part: v.Title, Duration: v.Duration}}
	}
	sel, err := chooseSelection(len(pages), opts, t.PreferredPage, 0, "video", "分P")
	if err != nil {
		return nil, err
	}
	res := &Resolved{
		Kind:  "video",
		Title: v.Title,
		Owner: v.Owner.Name,
		Cover: ensureHTTPS(v.Pic),
		Desc:  v.Desc,
	}
	for _, idx := range sel {
		pg := pages[idx-1]
		pid := pg.Page
		if pid <= 0 {
			pid = idx
		}
		part := strings.TrimSpace(pg.Part)
		label := fmt.Sprintf("P%02d", pid)
		pageURL := fmt.Sprintf("https://www.bilibili.com/video/%s", v.Bvid)
		if len(pages) > 1 {
			pageURL += fmt.Sprintf("?p=%d", pid)
		}
		task := &Task{
			Kind:       "video",
			GroupTitle: v.Title,
			Label:      label,
			PartTitle:  part,
			Owner:      v.Owner.Name,
			Cover:      res.Cover,
			TotalInSet: len(pages),
			PageURL:    pageURL,
			Meta: map[string]any{
				"type":     "video",
				"title":    v.Title,
				"bvid":     v.Bvid,
				"aid":      v.Aid,
				"cid":      pg.Cid,
				"page":     pid,
				"part":     part,
				"duration": pg.Duration,
				"owner":    v.Owner.Name,
			},
		}
		aid, cid, bvid := v.Aid, pg.Cid, v.Bvid
		pageRef := pageURL
		task.Fetch = func(c context.Context) (*PlayData, error) {
			p := map[string]string{
				"cid":   strconv.FormatInt(cid, 10),
				"qn":    "127",
				"fnval": "4048",
				"fnver": "0",
				"fourk": "1",
			}
			if bvid != "" {
				p["bvid"] = bvid
			} else {
				p["avid"] = strconv.FormatInt(aid, 10)
			}
			var pr UGCPlayResp
			if err := cl.apiGetJSON(c, apiBase+"/x/player/wbi/playurl", p, apiOpts{WBI: true, Referer: pageRef}, &pr); err != nil {
				return nil, err
			}
			return &pr.Data, nil
		}
		task.FetchSubs = func(c context.Context) ([]SubtitleItem, error) {
			return fetchSubtitles(c, cl, aid, bvid, cid, pageRef)
		}
		res.Tasks = append(res.Tasks, task)
	}
	return res, nil
}

func resolveBangumi(ctx context.Context, cl *Client, t inputTarget, opts ResolveOptions) (*Resolved, error) {
	params := map[string]string{}
	if t.SubKind == "ep" {
		params["ep_id"] = t.ID
	} else {
		params["season_id"] = t.ID
	}
	var resp PgcSeasonResp
	if err := cl.apiGetJSON(ctx, apiBase+"/pgc/view/web/season", params, apiOpts{WBI: false, Referer: "https://www.bilibili.com/"}, &resp); err != nil {
		return nil, err
	}
	s := resp.Result
	if s.Title == "" {
		return nil, errors.New("番剧信息为空，可能剧集不存在或地区受限")
	}
	mainEps := s.Episodes
	var extras []PgcEpisode
	for _, sec := range s.Section {
		if len(sec.Episodes) > 0 {
			extras = append(extras, sec.Episodes...)
		} else {
			extras = append(extras, sec.EpList...)
		}
	}
	targetMain := 0
	if t.SubKind == "ep" && !opts.All && opts.PartSpec == "" {
		for i, ep := range mainEps {
			if ep.GetEpID() == t.PreferredEp {
				targetMain = i + 1
				break
			}
		}
	}
	if t.PreferredEp > 0 && targetMain == 0 && opts.PartSpec == "" {
		for i, ep := range mainEps {
			if ep.GetEpID() == t.PreferredEp {
				targetMain = i + 1
				break
			}
		}
	}
	var sel []int
	if opts.All {
		if opts.PartSpec != "" {
			return nil, errors.New("--all 与 --part 不能同时使用")
		}
		if len(mainEps) == 0 {
			return nil, errors.New("没有找到正片剧集")
		}
		for i := range mainEps {
			sel = append(sel, i+1)
		}
	} else if opts.PartSpec != "" {
		if len(mainEps) == 0 {
			return nil, errors.New("没有找到正片剧集")
		}
		var err error
		sel, err = parseIndexSpec(opts.PartSpec, len(mainEps))
		if err != nil {
			return nil, err
		}
	} else if targetMain > 0 {
		sel = []int{targetMain}
	} else if t.PreferredEp > 0 {
		// EP may be in extras (PV / 花絮).
		for _, ep := range extras {
			if ep.GetEpID() == t.PreferredEp {
				opts.All = false
				mainEps = []PgcEpisode{ep}
				sel = []int{1}
				break
			}
		}
		if len(sel) == 0 {
			return nil, fmt.Errorf("未找到指定剧集 ep%d", t.PreferredEp)
		}
	} else {
		if len(mainEps) == 0 {
			return nil, errors.New("没有找到正片剧集")
		}
		sel = []int{1}
	}

	res := &Resolved{
		Kind:  "bangumi",
		Title: s.Title,
		Cover: ensureHTTPS(s.Cover),
		Desc:  s.Evaluate,
	}
	addEp := func(ep PgcEpisode, isExtra bool, displayIdx int) {
		epID := ep.GetEpID()
		partTitle := strings.TrimSpace(nonEmpty(ep.LongTitle, ep.Title))
		if partTitle == "" {
			partTitle = fmt.Sprintf("第%d话", displayIdx)
		}
		label := fmt.Sprintf("EP%02d", displayIdx)
		if isExtra {
			label = fmt.Sprintf("EXTRA%02d", displayIdx)
		}
		cover := ensureHTTPS(nonEmpty(ep.Cover, s.Cover))
		pageURL := fmt.Sprintf("https://www.bilibili.com/bangumi/play/ep%d", epID)
		aid, cid, bvid, epIDCopy := ep.Aid, ep.Cid, ep.Bvid, epID
		badge := ep.Badge
		meta := map[string]any{
			"type":          "bangumi",
			"title":         s.Title,
			"season_id":     s.SeasonID,
			"ep_id":         epID,
			"aid":           ep.Aid,
			"bvid":          ep.Bvid,
			"cid":           ep.Cid,
			"episode_title": partTitle,
			"badge":         ep.Badge,
			"duration_ms":   ep.Duration,
			"extra":         isExtra,
		}
		task := &Task{
			Kind:       "bangumi",
			GroupTitle: s.Title,
			Label:      label,
			PartTitle:  partTitle,
			Cover:      cover,
			TotalInSet: len(mainEps),
			PageURL:    pageURL,
			Meta:       meta,
		}
		task.Fetch = func(c context.Context) (*PlayData, error) {
			p := map[string]string{
				"ep_id": strconv.FormatInt(epIDCopy, 10),
				"qn":    "127",
				"fnval": "143312", // includes SDR 增强 (qn=122) on newer PGC endpoints
				"fnver": "0",
				"fourk": "1",
			}
			if cid != 0 {
				p["cid"] = strconv.FormatInt(cid, 10)
			}
			var pr PgcPlayV2Resp
			if err := cl.apiGetJSON(c, apiBase+"/pgc/player/web/v2/playurl", p, apiOpts{WBI: false, Referer: pageURL}, &pr); err != nil {
				if badge != "" {
					return nil, fmt.Errorf("%w（该集标记：%s，可能需要大会员或登录）", err, badge)
				}
				return nil, err
			}
			pd := pr.Result.VideoInfo
			if pd == nil {
				pd = &PlayData{
					Quality:        pr.Result.Quality,
					AcceptQuality:  pr.Result.AcceptQuality,
					Dash:           pr.Result.Dash,
					Durl:           pr.Result.Durl,
					IsPreview:      pr.Result.IsPreview,
					IsDRM:          pr.Result.IsDRM,
					SupportFormats: pr.Result.SupportFormats,
				}
			}
			return pd, nil
		}
		task.FetchSubs = func(c context.Context) ([]SubtitleItem, error) {
			return fetchSubtitles(c, cl, aid, bvid, cid, pageURL)
		}
		res.Tasks = append(res.Tasks, task)
	}
	for _, idx := range sel {
		addEp(mainEps[idx-1], false, idx)
	}
	if opts.All && opts.IncludeExtra {
		for i, ep := range extras {
			// Skip duplicates already included in main episodes.
			dup := false
			for _, m := range mainEps {
				if m.GetEpID() == ep.GetEpID() {
					dup = true
					break
				}
			}
			if !dup {
				addEp(ep, true, i+1)
			}
		}
	}
	return res, nil
}

func resolveCheese(ctx context.Context, cl *Client, t inputTarget, opts ResolveOptions) (*Resolved, error) {
	params := map[string]string{}
	if t.SubKind == "ep" {
		params["ep_id"] = t.ID
	} else {
		params["season_id"] = t.ID
	}
	var resp CheeseSeasonResp
	if err := cl.apiGetJSON(ctx, apiBase+"/pugv/view/web/season", params, apiOpts{WBI: false, Referer: "https://www.bilibili.com/"}, &resp); err != nil {
		return nil, err
	}
	d := resp.Data
	if d.Title == "" {
		return nil, errors.New("课程信息为空，可能课程不存在")
	}
	eps := d.Episodes
	if len(eps) == 0 {
		return nil, errors.New("课程没有可下载的课时")
	}
	target := 0
	if t.PreferredEp > 0 && !opts.All && opts.PartSpec == "" {
		for i, ep := range eps {
			if ep.ID == t.PreferredEp {
				target = i + 1
				break
			}
		}
		if target == 0 {
			return nil, fmt.Errorf("未找到指定课程单集 ep%d", t.PreferredEp)
		}
	}
	var sel []int
	var err error
	if opts.All {
		if opts.PartSpec != "" {
			return nil, errors.New("--all 与 --part 不能同时使用")
		}
		for i := range eps {
			sel = append(sel, i+1)
		}
	} else if opts.PartSpec != "" {
		sel, err = parseIndexSpec(opts.PartSpec, len(eps))
		if err != nil {
			return nil, err
		}
	} else if target > 0 {
		sel = []int{target}
	} else {
		sel = []int{1}
	}

	res := &Resolved{
		Kind:  "cheese",
		Title: d.Title,
		Cover: ensureHTTPS(d.Cover),
	}
	for _, idx := range sel {
		ep := eps[idx-1]
		partTitle := strings.TrimSpace(ep.Title)
		if partTitle == "" {
			partTitle = fmt.Sprintf("第%d课时", idx)
		}
		label := fmt.Sprintf("EP%02d", idx)
		cover := ensureHTTPS(d.Cover)
		pageURL := fmt.Sprintf("https://www.bilibili.com/cheese/play/ep%d", ep.ID)
		aid, cid, epID, status := ep.Aid, ep.Cid, ep.ID, ep.Status
		meta := map[string]any{
			"type":          "cheese",
			"title":         d.Title,
			"season_id":     d.SeasonID,
			"ep_id":         ep.ID,
			"aid":           ep.Aid,
			"cid":           ep.Cid,
			"episode_title": partTitle,
			"index":         ep.Index,
			"duration":      ep.Duration,
			"status":        ep.Status,
		}
		task := &Task{
			Kind:       "cheese",
			GroupTitle: d.Title,
			Label:      label,
			PartTitle:  partTitle,
			Cover:      cover,
			TotalInSet: len(eps),
			PageURL:    pageURL,
			Meta:       meta,
		}
		task.Fetch = func(c context.Context) (*PlayData, error) {
			if status == 2 {
				return nil, errors.New("该课时当前状态不可观看（可能未购买或已下架）")
			}
			p := map[string]string{
				"avid":  strconv.FormatInt(aid, 10),
				"ep_id": strconv.FormatInt(epID, 10),
				"cid":   strconv.FormatInt(cid, 10),
				"qn":    "127",
				"fnval": "4048",
				"fnver": "0",
				"fourk": "1",
			}
			var pr CheesePlayResp
			if err := cl.apiGetJSON(c, apiBase+"/pugv/player/web/playurl", p, apiOpts{WBI: false, Referer: pageURL}, &pr); err != nil {
				return nil, err
			}
			return &pr.Data, nil
		}
		task.FetchSubs = func(c context.Context) ([]SubtitleItem, error) {
			return fetchSubtitles(c, cl, aid, "", cid, pageURL)
		}
		res.Tasks = append(res.Tasks, task)
	}
	return res, nil
}

func resolveLive(ctx context.Context, cl *Client, t inputTarget) (*Resolved, error) {
	roomID, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil || roomID <= 0 {
		return nil, fmt.Errorf("直播间号无效: %q", t.ID)
	}
	var info LiveRoomInfoResp
	if err := cl.apiGetJSON(ctx, "https://api.live.bilibili.com/room/v1/Room/get_info",
		map[string]string{"room_id": strconv.FormatInt(roomID, 10)},
		apiOpts{Referer: fmt.Sprintf("https://live.bilibili.com/%d", roomID)}, &info); err != nil {
		return nil, err
	}
	room := info.Data
	if room.RoomID == 0 {
		return nil, errors.New("直播间信息为空，可能直播间号不存在")
	}
	anchor, roomTitle, status, err := cl.getInfoByRoom(ctx, room.RoomID)
	if err == nil {
		if roomTitle != "" {
			room.Title = roomTitle
		}
		if status >= 0 {
			room.LiveStatus = status
		}
	}
	cover := ensureHTTPS(nonEmpty(room.UserCover, room.Keyframe))
	pageURL := fmt.Sprintf("https://live.bilibili.com/%d", room.RoomID)
	area := strings.TrimSpace(room.ParentArea + " / " + room.AreaName)
	lt := &LiveTask{
		RoomID:   room.RoomID,
		ShortID:  room.ShortID,
		UID:      room.UID,
		Anchor:   anchor,
		Title:    room.Title,
		Status:   room.LiveStatus,
		LiveTime: room.LiveTime,
		Area:     area,
		Cover:    cover,
		PageURL:  pageURL,
		Meta: map[string]any{
			"type":      "live",
			"room_id":   room.RoomID,
			"short_id":  room.ShortID,
			"uid":       room.UID,
			"anchor":    anchor,
			"title":     room.Title,
			"status":    room.LiveStatus,
			"live_time": room.LiveTime,
			"area":      area,
		},
	}
	task := &Task{
		Kind:       "live",
		GroupTitle: room.Title,
		Label:      "LIVE",
		Owner:      anchor,
		Cover:      cover,
		TotalInSet: 1,
		PageURL:    pageURL,
		Live:       lt,
	}
	res := &Resolved{
		Kind:  "live",
		Title: room.Title,
		Owner: anchor,
		Cover: cover,
		Tasks: []*Task{task},
	}
	return res, nil
}

func fetchSubtitles(ctx context.Context, cl *Client, aid int64, bvid string, cid int64, referer string) ([]SubtitleItem, error) {
	p := map[string]string{"cid": strconv.FormatInt(cid, 10)}
	if bvid != "" {
		p["bvid"] = bvid
	}
	if aid != 0 {
		p["aid"] = strconv.FormatInt(aid, 10)
	}
	var pr PlayerV2Resp
	if err := cl.apiGetJSON(ctx, apiBase+"/x/player/wbi/v2", p, apiOpts{WBI: true, Referer: referer}, &pr); err != nil {
		return nil, err
	}
	return pr.Data.Subtitle.Subtitles, nil
}

func ensureHTTPS(u string) string {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(u, "//") {
		return "https:" + u
	}
	if strings.HasPrefix(strings.ToLower(u), "http://") {
		return "https://" + u[len("http://"):]
	}
	return u
}

func liveStatusText(status int) string {
	switch status {
	case 1:
		return "直播中"
	case 2:
		return "轮播中"
	case 0:
		return "未开播"
	default:
		return fmt.Sprintf("未知(%d)", status)
	}
}

func printResolvedInfo(res *Resolved) {
	kindName := map[string]string{"video": "普通投稿视频", "bangumi": "番剧/影视", "cheese": "课程", "live": "直播", "up": "UP主投稿列表", "fav": "收藏夹", "season": "合集"}[res.Kind]
	fmt.Println("标题: " + res.Title)
	fmt.Println("类型: " + kindName)
	if res.Owner != "" {
		fmt.Println("UP主/主播: " + res.Owner)
	}
	if res.Kind == "live" && len(res.Tasks) > 0 && res.Tasks[0].Live != nil {
		lt := res.Tasks[0].Live
		fmt.Printf("直播间: %d（主播 UID: %d）\n", lt.RoomID, lt.UID)
		fmt.Printf("状态: %s", liveStatusText(lt.Status))
		if lt.LiveTime != "" && lt.LiveTime != "0000-00-00 00:00:00" {
			fmt.Printf("（开播时间: %s）", lt.LiveTime)
		}
		fmt.Println()
		if lt.Area != "" && strings.Trim(lt.Area, " /") != "" {
			fmt.Println("分区: " + lt.Area)
		}
		return
	}
	if res.Desc != "" {
		fmt.Println("简介: " + truncRunes(strings.ReplaceAll(res.Desc, "\n", " "), 100))
	}
	fmt.Printf("可选条目: %d\n", len(res.Tasks))
	for i := 0; i < len(res.Tasks); i++ {
		t := res.Tasks[i]
		if res.Kind == "up" || res.Kind == "fav" || res.Kind == "season" {
			title := strings.TrimSpace(t.GroupTitle)
			if t.Label != "" {
				title += " [" + t.Label + "]"
			}
			fmt.Printf("  [%d/%d] %s\n", i+1, len(res.Tasks), title)
			continue
		}
		title := strings.TrimSpace(t.Label + " " + t.PartTitle)
		if t.TotalInSet > 1 {
			fmt.Printf("  [%d/%d] %s\n", i+1, len(res.Tasks), title)
		} else {
			fmt.Printf("  %s\n", title)
		}
	}
}

// resolveLivePlayInfo fetches the live stream descriptor for all qualities/codecs.
func fetchLivePlayInfo(ctx context.Context, cl *Client, roomID int64, qn int) (*LivePlayInfoResp, error) {
	referer := fmt.Sprintf("https://live.bilibili.com/%d", roomID)
	var resp LivePlayInfoResp
	if err := cl.apiGetJSON(ctx, "https://api.live.bilibili.com/xlive/web-room/v2/index/getRoomPlayInfo",
		map[string]string{
			"room_id":  strconv.FormatInt(roomID, 10),
			"protocol": "0,1",
			"format":   "0,1,2",
			"codec":    "0,1",
			"qn":       strconv.Itoa(qn),
			"platform": "web",
			"ptype":    "8",
			"dolby":    "5",
			"panorama": "1",
		}, apiOpts{WBI: false, Referer: referer, Timeout: 25 * time.Second}, &resp); err != nil {
		return nil, err
	}
	if resp.Data.PlayurlInfo == nil || resp.Data.PlayurlInfo.Playurl == nil {
		if resp.Data.LiveStatus == 0 {
			return nil, errors.New("直播间未开播")
		}
		return nil, errors.New("未获取到直播流信息")
	}
	return &resp, nil
}
