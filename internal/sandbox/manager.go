// Package sandbox is an optional Docker operations backend. Pi continues to own
// tools and the agent loop; the host owns authorization and container lifecycle.
package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cyberstrike-ai/internal/config"
	"cyberstrike-ai/internal/evidence"
	"github.com/google/uuid"
)

type Instance struct {
	Name      string    `json:"name"`
	Scope     string    `json:"scope"`
	Root      string    `json:"root"`
	Image     string    `json:"image"`
	Network   string    `json:"network"`
	CreatedAt time.Time `json:"created_at"`
}
type Manager struct {
	instance  string
	mu        sync.Mutex
	root      string
	instances map[string]Instance
	config    func() config.SandboxConfig
	run       func(context.Context, ...string) ([]byte, error)
}

var manager atomic.Pointer[Manager]

func Default() *Manager     { return manager.Load() }
func SetDefault(m *Manager) { manager.Store(m) }
func New(root string, cfg func() config.SandboxConfig, instanceID ...string) *Manager {
	abs, _ := filepath.Abs(root)
	_ = os.MkdirAll(abs, 0700)
	if real, e := filepath.EvalSymlinks(abs); e == nil {
		abs = real
	}
	key := abs
	if len(instanceID) > 0 {
		key += "\x00" + instanceID[0]
	}
	return &Manager{instance: shortHash(key), root: abs, config: cfg, instances: map[string]Instance{}, run: docker}
}
func docker(ctx context.Context, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, "docker", args...).CombinedOutput()
}
func (m *Manager) Enabled() bool { return m != nil && m.config().Enabled }
func shortHash(s string) string  { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:12]) }
func (m *Manager) Workspace(owner, conversation string) (string, error) {
	if owner == "" || conversation == "" {
		return "", errors.New("container execution must be bound to an authenticated user and session")
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,180}$`).MatchString(conversation) {
		return "", errors.New("invalid session workspace ID")
	}
	root := filepath.Join(m.root, "conversations", conversation)
	if e := os.MkdirAll(root, 0700); e != nil {
		return "", e
	}
	return root, nil
}
func (m *Manager) Ensure(ctx context.Context, scope, root string) (Instance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i, ok := m.instances[scope]; ok {
		return i, nil
	}
	cfg := m.config()
	if !cfg.Enabled {
		return Instance{}, errors.New("sandbox is not enabled")
	}
	if e := evidence.Validate(config.OperationsConfig{Sandbox: cfg}); e != nil {
		return Instance{}, e
	}
	root, e := filepath.Abs(root)
	if e != nil || !strings.HasPrefix(root, m.root+string(filepath.Separator)) || strings.ContainsAny(root, ",\n\r") {
		return Instance{}, errors.New("invalid sandbox workspace")
	}
	// Refuse symlinked workspaces rather than mounting an unexpected host path.
	real, e := filepath.EvalSymlinks(root)
	if e != nil || real != root {
		return Instance{}, errors.New("sandbox workspace must not contain symbolic links")
	}
	name := "csai-task-" + shortHash(scope)
	uid := os.Getuid()
	gid := os.Getgid()
	if uid == 0 {
		uid = 65532
		gid = 65532
		if e = os.Chown(root, uid, gid); e != nil {
			return Instance{}, e
		}
	}
	args := []string{"run", "--detach", "--name", name, "--label", "csai.managed=task", "--label", "csai.instance=" + m.instance, "--label", "csai.scope=" + shortHash(scope), "--user", fmt.Sprintf("%d:%d", uid, gid), "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--read-only", "--memory", strconv.Itoa(cfg.MemoryMiB) + "m", "--memory-swap", strconv.Itoa(cfg.MemoryMiB) + "m", "--cpus", strconv.FormatFloat(cfg.CPUs, 'f', 2, 64), "--pids-limit", strconv.Itoa(cfg.PIDs), "--network", cfg.Network, "--mount", "type=bind,source=" + root + ",target=" + root, "--tmpfs", "/tmp:rw,nosuid,nodev,size=268435456,mode=1777", "--workdir", root, "--env", "TMPDIR=/tmp", "--env", "HOME=/tmp", "--entrypoint", "/bin/sh", cfg.Image, "-c", "while :; do sleep 3600; done"}
	out, e := m.run(ctx, args...)
	if e != nil {
		return Instance{}, fmt.Errorf("failed to create sandbox (check Docker, image, and network configuration): %s", safeDockerError(out))
	}
	instance := Instance{Name: name, Scope: scope, Root: root, Image: cfg.Image, Network: cfg.Network, CreatedAt: time.Now().UTC()}
	m.instances[scope] = instance
	return instance, nil
}
func safeDockerError(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
func (m *Manager) Prepare(ctx context.Context, cmd *exec.Cmd, scope, root string) error {
	if !m.Enabled() {
		return nil
	}
	instance, e := m.Ensure(ctx, scope, root)
	if e != nil {
		return e
	}
	cwd := cmd.Dir
	if cwd == "" {
		cwd = root
	}
	cwd, e = Confine(root, cwd, true)
	if e != nil {
		return e
	}
	original := append([]string{}, cmd.Args...)
	if len(original) == 0 {
		return errors.New("empty command")
	}
	// Use the executable name from the configured command rather than a host-only
	// resolved PATH. Every argument remains a separate Docker exec argv element.
	original[0] = filepath.Base(original[0])
	execToken := uuid.NewString()
	args := []string{"docker", "exec", "--workdir", cwd, "--env", "CSAI_EXEC_TOKEN=" + execToken}
	env := os.Environ()
	for _, entry := range cmd.Env {
		if strings.HasPrefix(entry, "CSAI_HTTP_PROXY_CONFIG=") {
			args = append(args, "--env", "CSAI_HTTP_PROXY_CONFIG")
			env = append(env, entry)
		}
	}
	args = append(args, instance.Name)
	args = append(args, original...)
	path, e := exec.LookPath("docker")
	if e != nil {
		return e
	}
	cmd.Path = path
	cmd.Args = args
	cmd.Dir = ""
	cmd.Env = env
	cmd.Cancel = func() error {
		err := m.terminateExec(instance.Name, execToken)
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		return err
	}
	return nil
}

// terminateExec stops only the canceled docker-exec process tree inside the
// container, preserving the session container and /tmp for subsequent steps.
func (m *Manager) terminateExec(containerName, token string) error {
	if m == nil || containerName == "" || token == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	script := `for p in /proc/[0-9]*; do [ -r "$p/environ" ] || continue; if tr '\0' '\n' < "$p/environ" 2>/dev/null | grep -qxF "CSAI_EXEC_TOKEN=$1"; then pid="${p#/proc/}"; [ "$pid" != "$$" ] && kill -KILL "$pid" 2>/dev/null || true; fi; done`
	_, err := m.run(ctx, "exec", containerName, "/bin/sh", "-c", script, "sh", token)
	return err
}

func (m *Manager) Invalidate(scope string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	delete(m.instances, scope)
	m.mu.Unlock()
}
func (m *Manager) Stop(scope string) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	instance, ok := m.instances[scope]
	m.mu.Unlock()
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, e := m.run(ctx, "rm", "--force", instance.Name); e != nil {
		return errors.New("could not confirm sandbox stopped")
	}
	m.mu.Lock()
	delete(m.instances, scope)
	m.mu.Unlock()
	return nil
}
func (m *Manager) List() []Instance {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Instance{}
	for _, v := range m.instances {
		out = append(out, v)
	}
	return out
}
func (m *Manager) Status(ctx context.Context) map[string]any {
	out := map[string]any{"enabled": m.Enabled(), "instances": m.List()}
	data, e := m.run(ctx, "version", "--format", "{{json .Server}}")
	out["available"] = e == nil
	if e == nil {
		var v any
		_ = json.Unmarshal(data, &v)
		out["server"] = v
	}
	return out
}
func Confine(root, path string, existing bool) (string, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	path = filepath.Clean(path)
	rel, e := filepath.Rel(root, path)
	if e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("path is outside the sandbox workspace")
	}
	probe := path
	for {
		real, e := filepath.EvalSymlinks(probe)
		if e == nil {
			rr, e := filepath.Rel(root, real)
			if e != nil || rr == ".." || strings.HasPrefix(rr, ".."+string(filepath.Separator)) {
				return "", errors.New("symbolic link points outside the sandbox workspace")
			}
			break
		}
		if existing || !os.IsNotExist(e) {
			return "", e
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", e
		}
		probe = parent
	}
	return path, nil
}

// Reconcile is called only after the application's exclusive database lock is
// held. It removes prior-process containers owned by this exact installation.
func (m *Manager) Reconcile(ctx context.Context) error {
	if !m.Enabled() {
		return nil
	}
	out, e := m.run(ctx, "ps", "--all", "--quiet", "--filter", "label=csai.managed=task", "--filter", "label=csai.instance="+m.instance)
	if e != nil {
		return errors.New("Docker is unavailable; cannot reconcile old sandboxes")
	}
	for _, id := range strings.Fields(string(out)) {
		if !regexp.MustCompile(`^[a-f0-9]{12,64}$`).MatchString(id) {
			return errors.New("Docker returned an invalid container ID")
		}
		if _, e = m.run(ctx, "rm", "--force", id); e != nil {
			return errors.New("failed to clean up old sandbox")
		}
	}
	return nil
}
func (m *Manager) Close() error {
	if m == nil {
		return nil
	}
	for _, instance := range m.List() {
		if e := m.Stop(instance.Scope); e != nil {
			return e
		}
	}
	return nil
}
