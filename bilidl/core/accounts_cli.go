package core

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
)

func accountsJSONOutput(cl *Client, extra map[string]any) error {
	activeID, _ := cl.ActiveAccountIdentity()
	out := map[string]any{
		"ok":       true,
		"accounts": cl.ListAccounts(),
		"active":   activeID,
	}
	for k, v := range extra {
		out[k] = v
	}
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

func newAccountsCmd() *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "accounts",
		Short: "查看和管理多账号池（列表 / 切换 / 删除）",
		Long: `查看本地已保存的多个 B 站账号，并可手动切换当前账号或移除账号。

遇到风控（HTTP 412 / 429、接口 -412 等）或登录失效时，下载任务会自动切换到下一个
已保存账号并重新获取播放地址，继续断点续传。

添加账号：再次执行 bilidl login --qr / bilidl login --sms / bilidl login --cookie-file ...
不同 UID 会自动加入账号池，不再覆盖旧账号。`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return withClient(func(ctx context.Context, cl *Client) error {
				infos := cl.ListAccounts()
				if jsonOut {
					return accountsJSONOutput(cl, nil)
				}
				if len(infos) == 0 {
					fmt.Println("暂无已保存账号。使用 bilidl login --qr / login --sms / --cookie-file cookies.json login 添加账号。")
					return nil
				}
				activeID, activeLabel := cl.ActiveAccountIdentity()
				if activeLabel == "" {
					activeLabel = activeID
				}
				fmt.Printf("已保存账号: %d 个（当前: %s）\n", len(infos), activeLabel)
				for i, a := range infos {
					mark := " "
					if a.Active {
						mark = "*"
					}
					refresh := "无 Refresh Token"
					if a.HasRefresh {
						refresh = "含 Refresh Token"
					}
					status := "可用"
					if !a.LoggedIn {
						status = "未登录"
					}
					fmt.Printf("%s %d. %s  [%s, %s]\n", mark, i+1, a.Label, status, refresh)
				}
				fmt.Println("切换账号: bilidl accounts use <UID|序号>；删除账号: bilidl accounts remove <UID|序号>")
				return nil
			})
		},
	}
	cmd.PersistentFlags().BoolVar(&jsonOut, "json", false, "以 JSON 输出（脚本/GUI 使用）")

	useCmd := &cobra.Command{
		Use:   "use <UID|序号>",
		Short: "把指定账号设为当前账号",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withClient(func(ctx context.Context, cl *Client) error {
				info, err := cl.UseAccountRef(args[0])
				if err != nil {
					return err
				}
				if jsonOut {
					return accountsJSONOutput(cl, map[string]any{"message": "已切换到 " + info.Label, "account": info})
				}
				fmt.Printf("已切换当前账号: %s\n", info.Label)
				return nil
			})
		},
	}
	removeCmd := &cobra.Command{
		Use:   "remove <UID|序号>",
		Short: "从账号池删除指定账号",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withClient(func(ctx context.Context, cl *Client) error {
				removed, next, err := cl.RemoveAccountRef(args[0])
				if err != nil {
					return err
				}
				msg := "已删除账号: " + removed
				if cl.AccountCount() == 0 {
					msg += "，账号池已空"
				} else if next != "" {
					msg += "；当前账号: " + next
				}
				if jsonOut {
					return accountsJSONOutput(cl, map[string]any{"message": msg, "removed": removed, "next": next})
				}
				fmt.Println(msg)
				return nil
			})
		},
	}
	cmd.AddCommand(useCmd, removeCmd)
	return cmd
}
