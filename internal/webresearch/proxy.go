package webresearch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"cyberstrike-ai/internal/config"
)

type proxyState struct {
	active   string
	selected int
	switched time.Time
	failed   map[string]time.Time
}
type proxyRouter struct {
	mu     sync.Mutex
	states map[string]*proxyState
}

func normalizeProxy(value string) string {
	value = strings.TrimSpace(value)
	if value != "" && !strings.Contains(value, "://") {
		value = "http://" + value
	}
	return value
}

// Choose one route per user/tool invocation. Unlike the scanning tool's GET
// retries, the evidence/replay client never resends a request automatically.
func (r *proxyRouter) selectRoute(ctx context.Context, policy config.ProxyConfig) (string, func(bool), error) {
	if e := policy.Validate(); e != nil {
		return "", nil, e
	}
	switch policy.Mode {
	case "", "manual":
		return "", func(bool) {}, nil
	case "fixed":
		return normalizeProxy(policy.URL), func(bool) {}, nil
	}
	nodes := []string{}
	seen := map[string]bool{}
	add := func(value string) {
		value = normalizeProxy(value)
		if value != "" && !seen[value] {
			seen[value] = true
			nodes = append(nodes, value)
		}
	}
	for _, node := range strings.Split(policy.Pool, "\n") {
		add(node)
	}
	if policy.Source != "" {
		remote, e := proxySource(ctx, policy.Source)
		if e != nil && len(nodes) == 0 {
			return "", nil, e
		}
		for _, node := range remote {
			add(node)
		}
	}
	if len(nodes) == 0 || len(nodes) > 256 {
		return "", nil, errors.New("proxy pool is empty or has more than 256 nodes")
	}
	for _, node := range nodes {
		if e := (config.ProxyConfig{Mode: "fixed", URL: node}).Validate(); e != nil {
			return "", nil, errors.New("proxy pool contains an invalid node")
		}
	}
	raw, _ := json.Marshal(policy)
	sum := sha256.Sum256(raw)
	key := hex.EncodeToString(sum[:])
	now := time.Now()
	r.mu.Lock()
	if r.states == nil {
		r.states = map[string]*proxyState{}
	}
	state := r.states[key]
	if state == nil {
		if len(r.states) >= 512 {
			r.states = map[string]*proxyState{}
		}
		state = &proxyState{selected: -1, failed: map[string]time.Time{}}
		r.states[key] = state
	}
	if state.active != "" && state.failed[state.active].After(now) && now.Sub(state.switched) < time.Duration(policy.MinSwitchInterval)*time.Second {
		r.mu.Unlock()
		return "", nil, errors.New("proxy is cooling down and the minimum switch interval has not elapsed; request not sent")
	}
	start := -1
	for index, node := range nodes {
		if node == state.active {
			start = index
			break
		}
	}
	for node, until := range state.failed {
		if !until.After(now) {
			delete(state.failed, node)
		}
	}
	if start < 0 || start >= len(nodes) {
		start = 0
	} else if policy.Strategy == "round_robin" && now.Sub(state.switched) >= time.Duration(policy.MinSwitchInterval)*time.Second {
		start = (start + 1) % len(nodes)
	}
	selected := -1
	for i := 0; i < len(nodes); i++ {
		n := (start + i) % len(nodes)
		if !state.failed[nodes[n]].After(now) {
			selected = n
			break
		}
	}
	if selected < 0 {
		r.mu.Unlock()
		return "", nil, errors.New("all proxy pool nodes are cooling down; request not sent")
	}
	if state.active != nodes[selected] {
		state.switched = now
	}
	state.selected = selected
	state.active = nodes[selected]
	node := nodes[selected]
	r.mu.Unlock()
	report := func(ok bool) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if ok {
			delete(state.failed, node)
		} else {
			state.failed[node] = time.Now().Add(time.Duration(policy.Cooldown) * time.Second)
		}
	}
	return node, report, nil
}
func proxySource(ctx context.Context, source string) ([]string, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, e := http.NewRequestWithContext(ctx, "GET", source, nil)
	if e != nil {
		return nil, errors.New("invalid proxy source URL")
	}
	resp, e := client.Do(req)
	if e != nil {
		return nil, errors.New("failed to connect to proxy source")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errors.New("proxy source returned a non-success status")
	}
	raw, e := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if e != nil || len(raw) > 1<<20 {
		return nil, errors.New("proxy source response is invalid or too large")
	}
	var data any
	if json.Unmarshal(raw, &data) != nil {
		return strings.Fields(string(raw)), nil
	}
	if obj, ok := data.(map[string]any); ok {
		if v, exists := obj["proxies"]; exists {
			data = v
		} else {
			data = obj["data"]
		}
	}
	list, ok := data.([]any)
	if !ok {
		return nil, errors.New("proxy source has no node list")
	}
	out := []string{}
	for _, entry := range list {
		switch v := entry.(type) {
		case string:
			out = append(out, v)
		case map[string]any:
			if raw, ok := v["url"].(string); ok {
				out = append(out, raw)
				continue
			}
			host, _ := v["host"].(string)
			if host == "" {
				host, _ = v["ip"].(string)
			}
			scheme, _ := v["scheme"].(string)
			if scheme == "" {
				scheme = "http"
			}
			u := &url.URL{Scheme: scheme, Host: net.JoinHostPort(strings.Trim(host, "[]"), fmt.Sprint(v["port"]))}
			if user, ok := v["username"].(string); ok && user != "" {
				password, _ := v["password"].(string)
				u.User = url.UserPassword(user, password)
			}
			out = append(out, u.String())
		default:
			return nil, errors.New("invalid proxy source node format")
		}
	}
	return out, nil
}
