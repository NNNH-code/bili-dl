package core

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ---------- UP 主投稿 / 收藏夹 API ----------

type SpaceAccInfoResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Mid  int64  `json:"mid"`
		Name string `json:"name"`
		Face string `json:"face"`
		Sign string `json:"sign"`
	} `json:"data"`
}

type SpaceArcVideo struct {
	Aid         int64  `json:"aid"`
	Bvid        string `json:"bvid"`
	Title       string `json:"title"`
	Pic         string `json:"pic"`
	Created     int64  `json:"created"`
	Length      string `json:"length"`
	Description string `json:"description"`
	Author      string `json:"author"`
	Mid         int64  `json:"mid"`
}

type SpaceArcSearchResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		List struct {
			Vlist []SpaceArcVideo `json:"vlist"`
		} `json:"list"`
		Page struct {
			Pn    int `json:"pn"`
			Ps    int `json:"ps"`
			Count int `json:"count"`
		} `json:"page"`
	} `json:"data"`
}

type FavMedia struct {
	ID       int64  `json:"id"` // aid for video entries
	Type     int    `json:"type"`
	Title    string `json:"title"`
	Cover    string `json:"cover"`
	Bvid     string `json:"bvid"`
	Page     int    `json:"page"`
	Duration int64  `json:"duration"`
	Pubtime  int64  `json:"pubtime"`
	Upper    struct {
		Mid  int64  `json:"mid"`
		Name string `json:"name"`
	} `json:"upper"`
}

type FavResourceListResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Info struct {
			ID         int64  `json:"id"`
			Title      string `json:"title"`
			MediaCount int    `json:"media_count"`
			Upper      struct {
				Mid  int64  `json:"mid"`
				Name string `json:"name"`
			} `json:"upper"`
		} `json:"info"`
		Medias  []FavMedia `json:"medias"`
		HasMore bool       `json:"has_more"`
	} `json:"data"`
}

type collectionVideo struct {
	Aid      int64
	Bvid     string
	Title    string
	Cover    string
	Owner    string
	Duration int64
	Pubdate  int64
	Intro    string
	Source   string
	SourceID string
}

func parseClockDuration(s string) int64 {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 2 {
		return 0
	}
	var total int64
	for _, p := range parts {
		n, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64)
		if err != nil {
			return 0
		}
		total = total*60 + n
	}
	return total
}

func resolveUploader(ctx context.Context, cl *Client, t inputTarget, opts ResolveOptions) (*Resolved, error) {
	mid, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil || mid <= 0 {
		return nil, fmt.Errorf("UP 主 UID 无效: %q", t.ID)
	}
	referer := "https://space.bilibili.com/" + t.ID
	var info SpaceAccInfoResp
	if err := cl.apiGetJSON(ctx, apiBase+"/x/space/wbi/acc/info",
		map[string]string{"mid": t.ID}, apiOpts{WBI: true, Referer: referer}, &info); err != nil {
		return nil, fmt.Errorf("获取 UP 主信息失败: %w", err)
	}
	name := strings.TrimSpace(info.Data.Name)
	if name == "" {
		name = "UP主 " + t.ID
	}

	const pageSize = 50
	seen := map[string]bool{}
	var videos []collectionVideo
	fetched := 0
	for pn := 1; pn <= 500; pn++ {
		var resp SpaceArcSearchResp
		params := map[string]string{
			"mid":   t.ID,
			"ps":    strconv.Itoa(pageSize),
			"pn":    strconv.Itoa(pn),
			"order": "pubdate",
		}
		if err := cl.apiGetJSON(ctx, apiBase+"/x/space/wbi/arc/search", params,
			apiOpts{WBI: true, Referer: referer + "/video"}, &resp); err != nil {
			return nil, fmt.Errorf("获取 UP 主投稿列表失败（第 %d 页）: %w", pn, err)
		}
		vlist := resp.Data.List.Vlist
		if len(vlist) == 0 {
			break
		}
		fetched += len(vlist)
		for _, v := range vlist {
			bvid := strings.TrimSpace(v.Bvid)
			if bvid == "" || seen[bvid] {
				continue
			}
			seen[bvid] = true
			title := strings.TrimSpace(v.Title)
			if title == "" {
				title = bvid
			}
			owner := strings.TrimSpace(v.Author)
			if owner == "" {
				owner = name
			}
			videos = append(videos, collectionVideo{
				Aid:      v.Aid,
				Bvid:     bvid,
				Title:    title,
				Cover:    ensureHTTPS(v.Pic),
				Owner:    owner,
				Duration: parseClockDuration(v.Length),
				Pubdate:  v.Created,
				Intro:    v.Description,
				Source:   "up",
				SourceID: t.ID,
			})
		}
		count := resp.Data.Page.Count
		if count > 0 && fetched >= count {
			break
		}
		if len(vlist) < pageSize {
			break
		}
	}
	if len(videos) == 0 {
		return nil, fmt.Errorf("UP 主 %s 没有可下载的视频投稿", name)
	}
	allTasks := buildCollectionTasks(cl, videos)
	tasks, err := selectCollectionTasks(allTasks, opts)
	if err != nil {
		return nil, err
	}
	return &Resolved{
		Kind:  "up",
		Title: name,
		Owner: name,
		Cover: ensureHTTPS(info.Data.Face),
		Desc:  strings.TrimSpace(info.Data.Sign),
		Tasks: tasks,
	}, nil
}

func resolveFavlist(ctx context.Context, cl *Client, t inputTarget, opts ResolveOptions) (*Resolved, error) {
	fid := strings.TrimSpace(t.ID)
	if !reDigits.MatchString(fid) {
		return nil, fmt.Errorf("收藏夹 ID 无效: %q", t.ID)
	}
	seen := map[string]bool{}
	var videos []collectionVideo
	skipped := 0
	folderTitle := ""
	owner := ""
	for pn := 1; pn <= 500; pn++ {
		params := map[string]string{
			"media_id": fid,
			"pn":       strconv.Itoa(pn),
			"ps":       "20",
			"platform": "web",
		}
		var resp FavResourceListResp
		if err := cl.apiGetJSON(ctx, apiBase+"/x/v3/fav/resource/list", params,
			apiOpts{WBI: false, Referer: "https://space.bilibili.com/"}, &resp); err != nil {
			if pn == 1 {
				return nil, fmt.Errorf("获取收藏夹 %s 失败（可能需要登录账号或收藏夹不可见）: %w", fid, err)
			}
			return nil, fmt.Errorf("获取收藏夹 %s 失败（第 %d 页）: %w", fid, pn, err)
		}
		if pn == 1 {
			folderTitle = strings.TrimSpace(resp.Data.Info.Title)
			owner = strings.TrimSpace(resp.Data.Info.Upper.Name)
		}
		medias := resp.Data.Medias
		for _, m := range medias {
			if m.Type != 2 {
				skipped++
				continue
			}
			bvid := strings.TrimSpace(m.Bvid)
			if bvid == "" {
				skipped++
				continue
			}
			if seen[bvid] {
				continue
			}
			seen[bvid] = true
			title := strings.TrimSpace(m.Title)
			if title == "" {
				title = bvid
			}
			videos = append(videos, collectionVideo{
				Aid:      m.ID,
				Bvid:     bvid,
				Title:    title,
				Cover:    ensureHTTPS(m.Cover),
				Owner:    strings.TrimSpace(m.Upper.Name),
				Duration: m.Duration,
				Pubdate:  m.Pubtime,
				Source:   "fav",
				SourceID: fid,
			})
		}
		if !resp.Data.HasMore || len(medias) == 0 {
			break
		}
	}
	if folderTitle == "" {
		folderTitle = "收藏夹 " + fid
	}
	if len(videos) == 0 {
		if skipped > 0 {
			return nil, fmt.Errorf("收藏夹 %s 没有可下载的视频内容（已跳过 %d 项非视频内容）", folderTitle, skipped)
		}
		return nil, fmt.Errorf("收藏夹 %s 为空", folderTitle)
	}
	allTasks := buildCollectionTasks(cl, videos)
	tasks, err := selectCollectionTasks(allTasks, opts)
	if err != nil {
		return nil, err
	}
	desc := fmt.Sprintf("收藏夹 ID: %s", fid)
	if skipped > 0 {
		desc += fmt.Sprintf("；已跳过 %d 项非视频内容", skipped)
	}
	return &Resolved{
		Kind:  "fav",
		Title: folderTitle,
		Owner: owner,
		Desc:  desc,
		Tasks: tasks,
	}, nil
}

func selectCollectionTasks(tasks []*Task, opts ResolveOptions) ([]*Task, error) {
	if len(tasks) == 0 {
		return nil, errors.New("没有可下载的视频条目")
	}
	if strings.TrimSpace(opts.PartSpec) != "" {
		sel, err := parseIndexSpec(opts.PartSpec, len(tasks))
		if err != nil {
			return nil, err
		}
		if len(sel) == 0 {
			return nil, errors.New("--part 未指定有效条目")
		}
		out := make([]*Task, 0, len(sel))
		for _, n := range sel {
			out = append(out, tasks[n-1])
		}
		return out, nil
	}
	// 批量下载默认操作整个列表；formats 等只预览时默认取第一项，可用 --all 覆盖。
	if opts.All || opts.CollectionAll {
		return tasks, nil
	}
	return tasks[:1], nil
}

func buildCollectionTasks(cl *Client, videos []collectionVideo) []*Task {
	titleCount := map[string]int{}
	for _, v := range videos {
		titleCount[v.Title]++
	}
	tasks := make([]*Task, 0, len(videos))
	for _, v := range videos {
		item := v
		group := item.Title
		if titleCount[item.Title] > 1 {
			group = item.Title + " [" + item.Bvid + "]"
		}
		pageURL := "https://www.bilibili.com/video/" + item.Bvid
		meta := map[string]any{
			"type":   "video",
			"title":  item.Title,
			"bvid":   item.Bvid,
			"aid":    item.Aid,
			"owner":  item.Owner,
			"source": item.Source,
		}
		if item.Duration > 0 {
			meta["duration"] = item.Duration
		}
		if item.Pubdate > 0 {
			meta["pubdate"] = item.Pubdate
		}
		if item.SourceID != "" {
			meta["collection_id"] = item.SourceID
		}
		if item.Intro != "" {
			meta["description"] = item.Intro
		}
		task := &Task{
			Kind:       "video",
			GroupTitle: group,
			Label:      item.Bvid,
			Owner:      item.Owner,
			Cover:      item.Cover,
			TotalInSet: 1,
			PageURL:    pageURL,
			Meta:       meta,
		}
		task.Fetch = func(c context.Context) (*PlayData, error) {
			return fetchCollectionPlay(c, cl, task, item)
		}
		task.FetchSubs = func(c context.Context) ([]SubtitleItem, error) {
			return fetchCollectionSubs(c, cl, task, item)
		}
		tasks = append(tasks, task)
	}
	return tasks
}

func fetchCollectionView(ctx context.Context, cl *Client, item collectionVideo, referer string) (*ViewData, error) {
	params := map[string]string{}
	if item.Bvid != "" {
		params["bvid"] = item.Bvid
	} else if item.Aid > 0 {
		params["aid"] = strconv.FormatInt(item.Aid, 10)
	} else {
		return nil, errors.New("视频缺少 bvid/aid")
	}
	var resp ViewResp
	if err := cl.apiGetJSON(ctx, apiBase+"/x/web-interface/wbi/view", params,
		apiOpts{WBI: true, Referer: referer}, &resp); err != nil {
		return nil, err
	}
	v := resp.Data
	if v.Bvid == "" && v.Aid == 0 {
		return nil, errors.New("视频信息为空，可能视频不存在或已被删除")
	}
	return &v, nil
}

func fetchCollectionPlay(ctx context.Context, cl *Client, task *Task, item collectionVideo) (*PlayData, error) {
	v, err := fetchCollectionView(ctx, cl, item, task.PageURL)
	if err != nil {
		return nil, err
	}
	cid := v.Cid
	if len(v.Pages) > 0 && v.Pages[0].Cid > 0 {
		cid = v.Pages[0].Cid
	}
	if cid <= 0 {
		return nil, errors.New("视频信息缺少 cid")
	}
	if task != nil && task.Meta != nil {
		task.Meta["cid"] = cid
		if v.Aid > 0 {
			task.Meta["aid"] = v.Aid
		}
		if v.Bvid != "" {
			task.Meta["bvid"] = v.Bvid
		}
		if v.Duration > 0 {
			task.Meta["duration"] = v.Duration
		}
	}
	params := map[string]string{
		"cid":   strconv.FormatInt(cid, 10),
		"qn":    "127",
		"fnval": "4048",
		"fnver": "0",
		"fourk": "1",
	}
	bvid := nonEmpty(v.Bvid, item.Bvid)
	if bvid != "" {
		params["bvid"] = bvid
	} else {
		params["avid"] = strconv.FormatInt(v.Aid, 10)
	}
	var pr UGCPlayResp
	if err := cl.apiGetJSON(ctx, apiBase+"/x/player/wbi/playurl", params,
		apiOpts{WBI: true, Referer: task.PageURL}, &pr); err != nil {
		return nil, err
	}
	return &pr.Data, nil
}

func fetchCollectionSubs(ctx context.Context, cl *Client, task *Task, item collectionVideo) ([]SubtitleItem, error) {
	aid := item.Aid
	bvid := item.Bvid
	cid := metaInt64(task.Meta, "cid")
	if cid <= 0 || (aid <= 0 && bvid == "") {
		v, err := fetchCollectionView(ctx, cl, item, task.PageURL)
		if err != nil {
			return nil, err
		}
		aid = v.Aid
		bvid = nonEmpty(v.Bvid, bvid)
		cid = v.Cid
		if len(v.Pages) > 0 && v.Pages[0].Cid > 0 {
			cid = v.Pages[0].Cid
		}
	}
	return fetchSubtitles(ctx, cl, aid, bvid, cid, task.PageURL)
}

// ---------- 合集（season / lists）API ----------

type SeasonArchive struct {
	Aid      int64  `json:"aid"`
	Bvid     string `json:"bvid"`
	Title    string `json:"title"`
	Pic      string `json:"pic"`
	Duration int64  `json:"duration"`
	Pubdate  int64  `json:"pubdate"`
}

type SeasonArchivesResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Archives []SeasonArchive `json:"archives"`
		Meta     struct {
			Category    int    `json:"category"`
			Cover       string `json:"cover"`
			Description string `json:"description"`
			Mid         int64  `json:"mid"`
			Name        string `json:"name"`
			SeasonID    int64  `json:"season_id"`
			Total       int    `json:"total"`
			Title       string `json:"title"`
		} `json:"meta"`
		Page struct {
			PageNum  int `json:"page_num"`
			PageSize int `json:"page_size"`
			Total    int `json:"total"`
		} `json:"page"`
	} `json:"data"`
}

func resolveSeason(ctx context.Context, cl *Client, t inputTarget, opts ResolveOptions) (*Resolved, error) {
	if !reDigits.MatchString(t.OwnerID) || !reDigits.MatchString(t.ID) {
		return nil, fmt.Errorf("合集需要 UP 主 UID 与合集 ID（season:<UID>:<合集ID> 或合集页面链接）")
	}
	referer := "https://space.bilibili.com/" + t.OwnerID + "/lists/" + t.ID + "?type=season"
	seen := map[string]bool{}
	var videos []collectionVideo
	title := "合集 " + t.ID
	cover := ""
	owner := ""
	for pn := 1; pn <= 200; pn++ {
		var resp SeasonArchivesResp
		params := map[string]string{
			"mid":          t.OwnerID,
			"season_id":    t.ID,
			"sort_reverse": "false",
			"page_num":     strconv.Itoa(pn),
			"page_size":    "30",
		}
		if err := cl.apiGetJSON(ctx, apiBase+"/x/polymer/web-space/seasons_archives_list", params,
			apiOpts{WBI: false, Referer: referer}, &resp); err != nil {
			if pn == 1 {
				return nil, fmt.Errorf("获取合集 %s 失败: %w", t.ID, err)
			}
			return nil, fmt.Errorf("获取合集 %s 失败（第 %d 页）: %w", t.ID, pn, err)
		}
		if pn == 1 {
			if n := strings.TrimSpace(resp.Data.Meta.Name); n != "" {
				title = n
			} else if n := strings.TrimSpace(resp.Data.Meta.Title); n != "" {
				title = "合集·" + n
			}
			cover = ensureHTTPS(resp.Data.Meta.Cover)
			mid := resp.Data.Meta.Mid
			if mid <= 0 {
				mid, _ = strconv.ParseInt(t.OwnerID, 10, 64)
			}
			owner = fetchSeasonOwner(ctx, cl, mid, referer)
		}
		archives := resp.Data.Archives
		if len(archives) == 0 {
			break
		}
		for _, a := range archives {
			bvid := strings.TrimSpace(a.Bvid)
			if bvid == "" || seen[bvid] {
				continue
			}
			seen[bvid] = true
			itemTitle := strings.TrimSpace(a.Title)
			if itemTitle == "" {
				itemTitle = bvid
			}
			videos = append(videos, collectionVideo{
				Aid:      a.Aid,
				Bvid:     bvid,
				Title:    itemTitle,
				Cover:    ensureHTTPS(a.Pic),
				Owner:    owner,
				Duration: a.Duration,
				Pubdate:  a.Pubdate,
				Source:   "season",
				SourceID: t.ID,
			})
		}
		total := resp.Data.Page.Total
		if total <= 0 {
			total = resp.Data.Meta.Total
		}
		if (total > 0 && len(seen) >= total) || len(archives) < 30 {
			break
		}
	}
	if len(videos) == 0 {
		return nil, fmt.Errorf("合集 %s 中没有可下载的视频", t.ID)
	}
	allTasks := buildCollectionTasks(cl, videos)
	tasks, err := selectCollectionTasks(allTasks, opts)
	if err != nil {
		return nil, err
	}
	return &Resolved{
		Kind:  "season",
		Title: title,
		Owner: owner,
		Cover: cover,
		Desc:  "合集 ID: " + t.ID,
		Tasks: tasks,
	}, nil
}

// fetchSeasonOwner resolves the UP owner name for a season/collection page.
// The seasons_archives_list response carries only meta.mid, so the old parser
// left Owner empty and templates like {up}/{title} produced paths starting
// with a separator or a literal "未知UP主". Fall back to the UID when the
// profile request fails so Owner is never empty.
func fetchSeasonOwner(ctx context.Context, cl *Client, mid int64, referer string) string {
	if mid <= 0 {
		return "未知UP主"
	}
	var info SpaceAccInfoResp
	params := map[string]string{"mid": strconv.FormatInt(mid, 10)}
	if err := cl.apiGetJSON(ctx, apiBase+"/x/space/wbi/acc/info", params,
		apiOpts{WBI: true, Referer: "https://space.bilibili.com/" + strconv.FormatInt(mid, 10)}, &info); err == nil {
		if name := strings.TrimSpace(info.Data.Name); name != "" {
			return name
		}
	}
	return fmt.Sprintf("UP主 %d", mid)
}
