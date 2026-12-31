package nettest

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"prxtui/internal/core"
	"prxtui/internal/model"
)

const (
	probeStartupTimeout = 8 * time.Second
	probeMaxChunkSize   = 16
	probeOutputLimit    = 300
)

type realJob struct {
	profile  model.Profile
	coreType string
}

type probeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (p *probeBuffer) Write(data []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.b.Write(data)
}

func (p *probeBuffer) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.b.String()
}

// RunRealBatch 对每个节点执行真实代理连接测试：
// 启动临时核心进程，通过该节点请求测速 URL，返回端到端 HTTP 延迟。
// 每个节点保证回调一次；节点失败不会影响同批其他节点。
func RunRealBatch(ctx context.Context, cfg *model.Config, home string, profiles []model.Profile, fn func(Result)) {
	if cfg == nil {
		cfg = model.DefaultConfig()
	}
	concurrency := cfg.SpeedTest.Concurrency
	if concurrency <= 0 {
		concurrency = 8
	}
	if concurrency > probeMaxChunkSize {
		concurrency = probeMaxChunkSize
	}
	if concurrency < 1 {
		concurrency = 1
	}

	jobs := make([]realJob, 0, len(profiles))
	for _, p := range profiles {
		if err := p.Validate(); err != nil {
			fn(Result{ProfileID: p.ID, Err: err})
			continue
		}
		coreType := core.ResolveCore(cfg, &p)
		if _, err := core.FindBinary(cfg, home, coreType); err != nil {
			fn(Result{ProfileID: p.ID, Err: err})
			continue
		}
		if _, err := core.BuildProbeConfig(cfg, coreType, []core.ProbeTarget{{Profile: p, Port: 1080}}); err != nil {
			fn(Result{ProfileID: p.ID, Err: err})
			continue
		}
		jobs = append(jobs, realJob{profile: p, coreType: coreType})
	}

	for _, coreType := range []string{model.CoreXray, model.CoreSingBox} {
		group := make([]realJob, 0)
		for _, j := range jobs {
			if j.coreType == coreType {
				group = append(group, j)
			}
		}
		for start := 0; start < len(group); start += concurrency {
			end := start + concurrency
			if end > len(group) {
				end = len(group)
			}
			chunk := group[start:end]
			if err := ctx.Err(); err != nil {
				for _, j := range chunk {
					fn(Result{ProfileID: j.profile.ID, Err: err})
				}
				continue
			}
			if err := runProbeChunk(ctx, cfg, home, coreType, chunk, fn); err != nil {
				// 某个节点配置可能被核心拒绝（例如新版 Xray 拒绝无 TLS 的 VLESS），
				// 或临时端口冲突；拆成单节点重试以隔离坏节点。
				for _, j := range chunk {
					if ctx.Err() != nil {
						fn(Result{ProfileID: j.profile.ID, Err: ctx.Err()})
						continue
					}
					if singleErr := runProbeChunk(ctx, cfg, home, coreType, []realJob{j}, fn); singleErr != nil {
						fn(Result{ProfileID: j.profile.ID, Err: singleErr})
					}
				}
			}
		}
	}
}

// runProbeChunk 启动一个核心进程承载整批节点，逐个通过独立本地 SOCKS 端口探测。
// 仅在核心未能启动时返回错误（此时不触发任何回调），便于调用方降级为单节点隔离。
func runProbeChunk(ctx context.Context, cfg *model.Config, home, coreType string, jobs []realJob, fn func(Result)) error {
	if len(jobs) == 0 {
		return nil
	}
	targets := make([]core.ProbeTarget, 0, len(jobs))
	usedPorts := map[int]bool{}
	for _, j := range jobs {
		port, err := freeLocalPort(usedPorts)
		if err != nil {
			return err
		}
		usedPorts[port] = true
		targets = append(targets, core.ProbeTarget{Profile: j.profile, Port: port})
	}
	data, err := core.BuildProbeConfig(cfg, coreType, targets)
	if err != nil {
		return err
	}
	bin, err := core.FindBinary(cfg, home, coreType)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "prxtui-realprobe-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, data, 0o600); err != nil {
		return err
	}

	cmd := exec.Command(bin, "run", "-c", cfgPath)
	cmd.Dir = dir
	env := os.Environ()
	if coreType == model.CoreXray {
		env = append(env, "XRAY_LOCATION_ASSET="+filepath.Dir(bin))
	}
	cmd.Env = env
	var output probeBuffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动 %s 探测进程失败: %w", coreType, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	exited := false
	var exitErr error
	defer func() {
		if exited {
			return
		}
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		select {
		case exitErr = <-done:
		case <-time.After(2 * time.Second):
		}
		exited = true
		_ = exitErr
	}()

	ready := make([]bool, len(targets))
	remaining := len(targets)
	deadline := time.Now().Add(probeStartupTimeout)
	for remaining > 0 {
		select {
		case exitErr = <-done:
			exited = true
			return fmt.Errorf("%s 探测进程启动失败: %s", coreType, probeOutput(output.String(), exitErr))
		default:
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s 探测进程启动超时: %s", coreType, probeOutput(output.String(), nil))
		}
		for i, t := range targets {
			if ready[i] {
				continue
			}
			conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", t.Port), 150*time.Millisecond)
			if err == nil {
				_ = conn.Close()
				ready[i] = true
				remaining--
			}
		}
		if remaining > 0 {
			time.Sleep(40 * time.Millisecond)
		}
	}

	chunkCtx, cancel := context.WithTimeout(ctx, timeoutOf(cfg)+probeStartupTimeout)
	defer cancel()
	targetURL := pingURL(cfg)
	var wg sync.WaitGroup
	for i := range jobs {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			addr := fmt.Sprintf("127.0.0.1:%d", targets[i].Port)
			ms, err := probeTargetLatency(chunkCtx, cfg, addr, targetURL)
			fn(Result{ProfileID: jobs[i].profile.ID, LatencyMs: ms, Err: err})
		}()
	}
	wg.Wait()
	return nil
}

func probeTargetLatency(ctx context.Context, cfg *model.Config, proxyAddr, targetURL string) (int, error) {
	nodeCtx, cancel := context.WithTimeout(ctx, timeoutOf(cfg))
	defer cancel()
	minMs := 0
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if err := nodeCtx.Err(); err != nil {
			if lastErr == nil {
				lastErr = err
			}
			break
		}
		ms, err := LatencyViaProxy(nodeCtx, cfg, proxyAddr, targetURL)
		if err != nil {
			lastErr = err
			continue
		}
		if ms > 0 && (minMs == 0 || ms < minMs) {
			minMs = ms
		}
	}
	if minMs > 0 {
		return minMs, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("真连接测速失败")
	}
	return 0, lastErr
}

func freeLocalPort(used map[int]bool) (int, error) {
	for i := 0; i < 20; i++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 0, err
		}
		port := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		if !used[port] {
			return port, nil
		}
	}
	return 0, fmt.Errorf("无法分配本地探测端口")
}

func probeOutput(raw string, err error) string {
	s := strings.TrimSpace(raw)
	if len(s) > probeOutputLimit {
		s = s[len(s)-probeOutputLimit:]
	}
	if s == "" && err != nil {
		s = err.Error()
	}
	if s == "" {
		return "无输出"
	}
	return strings.ReplaceAll(s, "\n", " | ")
}
