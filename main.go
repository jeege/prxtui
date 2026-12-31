// prxtui 是参考 v2rayN 的终端代理管理工具，支持 Xray 与 sing-box 双核心。
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"prxtui/internal/core"
	"prxtui/internal/model"
	"prxtui/internal/store"
	"prxtui/internal/sysproxy"
	"prxtui/internal/ui"
)

// appVersion 可在构建时通过 -ldflags "-X main.appVersion=x.y.z" 覆盖。
var appVersion = "1.0.0"

func main() {
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "start":
			os.Exit(runStart(args[1:]))
		case "stop":
			os.Exit(runStop(args[1:]))
		case "status":
			os.Exit(runStatus(args[1:]))
		case "help", "--help", "-h":
			printUsage(os.Stdout)
			return
		}
	}
	os.Exit(runTUI(args))
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, `prxtui %s - 终端代理管理工具（TUI）

用法:
  prxtui [选项]                             启动 TUI（退出后核心保持后台运行）
  prxtui start [-home DIR] [-core NAME]     在后台启动核心并设置系统代理
  prxtui stop [-home DIR]                   停止后台核心并清除系统代理
  prxtui status [-home DIR]                 查看后台核心状态（未运行时退出码为 1）

TUI / 通用选项:
  -home DIR          配置目录（默认使用 PRXTUI_HOME 或系统用户配置目录下的 prxtui）
  -version           显示版本信息
  -export-config     将当前激活节点的核心配置输出到标准输出并退出
  -core NAME         配合 -export-config 或 start 指定核心：xray 或 sing-box
  -list-profiles     列出所有节点并退出
`, appVersion)
}

func runTUI(args []string) int {
	fs := flag.NewFlagSet("prxtui", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { printUsage(fs.Output()) }
	var (
		homeFlag     = fs.String("home", "", "配置目录")
		versionFlag  = fs.Bool("version", false, "显示版本信息")
		exportFlag   = fs.Bool("export-config", false, "输出当前激活节点的核心配置")
		exportCore   = fs.String("core", "", "指定核心：xray 或 sing-box")
		listProfiles = fs.Bool("list-profiles", false, "列出所有节点")
	)
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if *versionFlag {
		fmt.Println("prxtui", appVersion)
		return 0
	}

	home, err := store.ResolveHome(*homeFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		return 1
	}
	st, err := store.Open(home)
	if err != nil {
		fmt.Fprintln(os.Stderr, "打开配置失败:", err)
		return 1
	}

	if *listProfiles {
		for _, p := range st.Profiles {
			mark := " "
			if p.ID == st.Config.IndexID {
				mark = "*"
			}
			fmt.Printf("%s %-8s %-24s %s  [%s]\n", mark, p.DisplayType(), p.Remarks, p.Addr(), p.DelayDisplay())
		}
		return 0
	}

	if *exportFlag {
		coreType, data, err := core.Build(buildInputForStore(st, *exportCore))
		if err != nil {
			fmt.Fprintln(os.Stderr, "生成配置失败:", err)
			return 1
		}
		fmt.Fprintf(os.Stderr, "# core: %s\n", coreType)
		os.Stdout.Write(data)
		return 0
	}

	if err := ui.Run(st, core.NewDaemon(home)); err != nil {
		fmt.Fprintln(os.Stderr, "运行失败:", err)
		return 1
	}
	return 0
}

func buildInputForStore(st *store.Store, coreOverride string) core.BuildInput {
	var active *model.Profile
	if p := st.ActiveProfile(); p != nil {
		c := p.Clone()
		active = &c
	}
	var routing *model.RoutingItem
	if r := model.ActiveRouting(st.Routings); r != nil {
		c := r.Clone()
		routing = &c
	}
	return core.BuildInput{
		Config:   st.Config,
		Profiles: st.Profiles,
		Active:   active,
		Routing:  routing,
		Core:     coreOverride,
		Home:     st.Home,
	}
}

func runStart(args []string) int {
	fs := flag.NewFlagSet("prxtui start", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	homeFlag := fs.String("home", "", "配置目录")
	coreFlag := fs.String("core", "", "指定核心：xray 或 sing-box")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	home, err := store.ResolveHome(*homeFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		return 1
	}
	st, err := store.Open(home)
	if err != nil {
		fmt.Fprintln(os.Stderr, "打开配置失败:", err)
		return 1
	}
	if st.ActiveProfile() == nil {
		fmt.Fprintln(os.Stderr, "启动失败: 尚未激活节点，请先在 TUI 中选择活动节点")
		return 1
	}
	daemon := core.NewDaemon(home)
	wasRunning := daemon.Running()
	coreType, err := daemon.Start(buildInputForStore(st, *coreFlag))
	if err != nil {
		fmt.Fprintln(os.Stderr, "启动失败:", err)
		return 1
	}
	addr := core.LocalProxyAddr(st.Config)
	if err := sysproxy.Apply(st.Config, addr); err != nil {
		fmt.Fprintf(os.Stderr, "警告: 设置系统代理失败: %v\n", err)
	}
	state, _ := daemon.Status()
	if wasRunning {
		fmt.Printf("prxtui 核心已在后台运行: %s", coreType)
	} else {
		fmt.Printf("prxtui 核心已在后台启动: %s", coreType)
	}
	if state != nil {
		fmt.Printf(" (PID %d)", state.PID)
	}
	fmt.Println()
	fmt.Printf("本地代理: %s\n", addr)
	if state != nil {
		fmt.Printf("配置文件: %s\n", state.Config)
		fmt.Printf("日志文件: %s\n", state.LogFile)
	}
	switch st.Config.Proxy.Type {
	case model.SysProxySet:
		fmt.Println("系统代理: 已设置")
	case model.SysProxyClear:
		fmt.Println("系统代理: 已清除")
	default:
		fmt.Println("系统代理: 未修改")
	}
	return 0
}

func runStop(args []string) int {
	fs := flag.NewFlagSet("prxtui stop", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	homeFlag := fs.String("home", "", "配置目录")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	home, err := store.ResolveHome(*homeFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		return 1
	}
	st, err := store.Open(home)
	if err != nil {
		fmt.Fprintln(os.Stderr, "打开配置失败:", err)
		return 1
	}
	daemon := core.NewDaemon(home)
	wasRunning := daemon.Running()
	if err := daemon.Stop(); err != nil {
		fmt.Fprintln(os.Stderr, "停止失败:", err)
		return 1
	}
	if wasRunning {
		fmt.Println("prxtui 核心已停止")
	} else {
		fmt.Println("核心未在运行")
	}
	if st.Config.Proxy.Type != model.SysProxyUnchanged {
		c := *st.Config
		c.Proxy.Type = model.SysProxyClear
		if err := sysproxy.Apply(&c, ""); err != nil {
			fmt.Fprintf(os.Stderr, "警告: 清除系统代理失败: %v\n", err)
		} else {
			fmt.Println("系统代理: 已清除")
		}
	}
	return 0
}

func runStatus(args []string) int {
	fs := flag.NewFlagSet("prxtui status", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	homeFlag := fs.String("home", "", "配置目录")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	home, err := store.ResolveHome(*homeFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		return 1
	}
	st, err := store.Open(home)
	if err != nil {
		fmt.Fprintln(os.Stderr, "打开配置失败:", err)
		return 1
	}
	daemon := core.NewDaemon(home)
	state, err := daemon.Status()
	if err != nil {
		fmt.Println("核心: 未运行")
		fmt.Printf("系统代理: %s\n", sysproxy.Current())
		return 1
	}
	fmt.Printf("核心: %s 运行中\n", state.Core)
	fmt.Printf("PID: %d\n", state.PID)
	fmt.Printf("启动时间: %s\n", state.StartedAt.Format("2006-01-02 15:04:05"))
	fmt.Printf("本地代理: %s\n", core.LocalProxyAddr(st.Config))
	fmt.Printf("二进制: %s\n", state.Binary)
	fmt.Printf("配置文件: %s\n", state.Config)
	fmt.Printf("日志文件: %s\n", state.LogFile)
	if p := st.ActiveProfile(); p != nil {
		fmt.Printf("活动节点: %s (%s %s)\n", p.Remarks, p.DisplayType(), p.Addr())
	}
	fmt.Printf("系统代理: %s\n", sysproxy.Current())
	return 0
}
