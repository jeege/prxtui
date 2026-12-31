// Package nettest 提供节点延迟测试与下载测速。
package nettest

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"golang.org/x/net/proxy"

	"prxtui/internal/model"
)

// Result 是单个节点的测速结果。
type Result struct {
	ProfileID string
	LatencyMs int
	SpeedMBps float64
	Err       error
}

func timeoutOf(cfg *model.Config) time.Duration {
	if cfg == nil || cfg.SpeedTest.Timeout <= 0 {
		return 10 * time.Second
	}
	return time.Duration(cfg.SpeedTest.Timeout) * time.Second
}

func pingURL(cfg *model.Config) string {
	if cfg != nil && cfg.SpeedTest.PingURL != "" {
		return cfg.SpeedTest.PingURL
	}
	return "https://www.gstatic.com/generate_204"
}

func speedURL(cfg *model.Config) string {
	if cfg != nil && cfg.SpeedTest.SpeedURL != "" {
		return cfg.SpeedTest.SpeedURL
	}
	return "https://speed.cloudflare.com/__down?bytes=10000000"
}

func proxyClient(proxyAddr string) (*http.Client, error) {
	dialer, err := proxy.SOCKS5("tcp", proxyAddr, nil, proxy.Direct)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			d := dialer
			if cd, ok := dialer.(proxy.ContextDialer); ok {
				return cd.DialContext(ctx, network, addr)
			}
			return d.Dial(network, addr)
		},
		DisableKeepAlives: true,
	}
	return &http.Client{Transport: transport}, nil
}

// LatencyViaProxy 通过本地代理请求指定 URL 并返回耗时（毫秒）。
func LatencyViaProxy(ctx context.Context, cfg *model.Config, proxyAddr, target string) (int, error) {
	client, err := proxyClient(proxyAddr)
	if err != nil {
		return 0, err
	}
	cctx, cancel := context.WithTimeout(ctx, timeoutOf(cfg))
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, target, nil)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	ms := int(time.Since(start).Milliseconds())
	if ms <= 0 {
		ms = 1
	}
	if resp.StatusCode >= 400 {
		return ms, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return ms, nil
}

// TcpLatency 直连节点地址测量 TCP 握手延迟（毫秒）。
func TcpLatency(ctx context.Context, p *model.Profile, timeout time.Duration) (int, error) {
	target := net.JoinHostPort(p.Address, fmt.Sprintf("%d", p.Port))
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	d := net.Dialer{}
	start := time.Now()
	conn, err := d.DialContext(cctx, "tcp", target)
	if err != nil {
		return 0, err
	}
	conn.Close()
	ms := int(time.Since(start).Milliseconds())
	if ms <= 0 {
		ms = 1
	}
	return ms, nil
}

// TestLatency 测试单个节点延迟：核心运行时经由本地代理请求 PingURL，否则回退 TCP 握手。
func TestLatency(ctx context.Context, cfg *model.Config, p model.Profile, proxyAddr string) (int, error) {
	if proxyAddr != "" {
		ms, err := LatencyViaProxy(ctx, cfg, proxyAddr, pingURL(cfg))
		if err == nil {
			return ms, nil
		}
	}
	return TcpLatency(ctx, &p, timeoutOf(cfg))
}

// SpeedTest 通过本地代理下载测速，返回 MB/s。
func SpeedTest(ctx context.Context, cfg *model.Config, proxyAddr string) (float64, error) {
	if proxyAddr == "" {
		return 0, fmt.Errorf("核心未运行，无法测速")
	}
	client, err := proxyClient(proxyAddr)
	if err != nil {
		return 0, err
	}
	timeout := timeoutOf(cfg)
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, speedURL(cfg), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "prxtui/1.0")
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	n, copyErr := io.Copy(io.Discard, resp.Body)
	elapsed := time.Since(start).Seconds()
	if copyErr != nil && n == 0 {
		return 0, copyErr
	}
	if elapsed <= 0 {
		elapsed = 0.001
	}
	return float64(n) / 1024 / 1024 / elapsed, nil
}

// TestInteractiveLatency 通过本地代理请求（可指定 URL），用于常规连通性测试。
func TestInteractiveLatency(ctx context.Context, cfg *model.Config, proxyAddr string) (int, error) {
	if proxyAddr == "" {
		return 0, fmt.Errorf("核心未运行")
	}
	u, err := url.Parse(pingURL(cfg))
	if err != nil {
		return 0, err
	}
	return LatencyViaProxy(ctx, cfg, proxyAddr, u.String())
}

// RunBatch 并发测试多个节点延迟，每个节点保证回调一次。
func RunBatch(ctx context.Context, cfg *model.Config, profiles []model.Profile, proxyAddr string, fn func(Result)) {
	concurrency := 8
	if cfg != nil && cfg.SpeedTest.Concurrency > 0 {
		concurrency = cfg.SpeedTest.Concurrency
	}
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for _, p := range profiles {
		p := p
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				fn(Result{ProfileID: p.ID, Err: ctx.Err()})
				return
			}
			defer func() { <-sem }()
			ms, err := TestLatency(ctx, cfg, p, proxyAddr)
			fn(Result{ProfileID: p.ID, LatencyMs: ms, Err: err})
		}()
	}
	wg.Wait()
}
