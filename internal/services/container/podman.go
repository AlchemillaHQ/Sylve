// SPDX-License-Identifier: BSD-2-Clause

package container

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	"github.com/alchemillahq/sylve/internal/logger"
	storagezfs "github.com/alchemillahq/sylve/pkg/storage/zfs"
	"github.com/alchemillahq/sylve/pkg/utils"
)

const (
	podmanBinary   = "/usr/local/bin/podman"
	cniPlugins     = "/usr/local/libexec/cni"
	aardvarkBinary = "/usr/local/bin/aardvark-dns"
	dnsmasqBinary  = "/usr/local/sbin/dnsmasq"
	runDir         = "/var/run/sylve/podman"
	dnsnameDir     = "/run/containers/cni/dnsname"
	commandPath    = "/sbin:/bin:/usr/sbin:/usr/bin:/usr/local/sbin:/usr/local/bin"
	podmanURL      = "http://podman/v5.0.0"
	apiURL         = podmanURL + "/libpod"

	backendCNI      = "cni"
	backendNetavark = "netavark"
	dnsBindPort     = 5300
)

var netavarkBinary = "/usr/local/libexec/podman/netavark"

func networkBackend() string {
	if _, err := os.Stat(netavarkBinary); err == nil {
		return backendNetavark
	}
	return backendCNI
}

func (s *Service) path(elem ...string) string {
	return filepath.Join(append([]string{s.DataDir}, elem...)...)
}

func (s *Service) podmanEnv(pool string) []string {
	env := []string{
		"PATH=" + commandPath,
		"HOME=" + s.path("home"),
		"CONTAINERS_CONF=" + s.path("pools", pool, "containers.conf"),
		"CONTAINERS_STORAGE_CONF=" + s.path("pools", pool, "storage.conf"),
		"REGISTRY_AUTH_FILE=" + s.path("auth.json"),
	}
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy"} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

func (s *Service) podmanCommand(ctx context.Context, pool string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, podmanBinary, args...)
	cmd.Env = s.podmanEnv(pool)
	return cmd
}

func (s *Service) podman(ctx context.Context, pool string, env []string, args ...string) (string, error) {
	cmd := s.podmanCommand(ctx, pool, args...)
	cmd.Env = append(cmd.Env, env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(stderr.String()), "Error: "))
		if message == "" {
			message = err.Error()
		}
		return "", fmt.Errorf("podman_%s_failed: %s", args[0], message)
	}
	return stdout.String(), nil
}

type podmanService struct {
	process *os.Process
	binary  os.FileInfo
	exited  chan struct{}
}

// api sends body as JSON to the pool's podman service and decodes the reply
// into out. Failures read like the matching podman command's:
// podman_<command>_failed.
func (s *Service) api(ctx context.Context, pool, command, method, path string, body, out any) error {
	response, err := s.request(ctx, pool, command, method, path, body)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if out == nil || response.StatusCode == http.StatusNoContent || response.StatusCode == http.StatusNotModified {
		return nil
	}
	return json.NewDecoder(response.Body).Decode(out)
}

// request calls the pool's podman service, starting it when nothing answers
// on its socket. Every podman command loads the whole store before doing
// anything; the service loads it once and runs until Sylve exits or the pool
// is released.
func (s *Service) request(ctx context.Context, pool, command, method, path string, body any) (*http.Response, error) {
	s.stopUpgradedService(pool)
	response, err := s.send(ctx, pool, method, path, body)
	if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
		if err = s.startService(ctx, pool); err != nil {
			return nil, err
		}
		response, err = s.send(ctx, pool, method, path, body)
	}
	if err != nil {
		return nil, fmt.Errorf("podman_%s_failed: %w", command, err)
	}
	if response.StatusCode >= http.StatusBadRequest {
		return nil, failure(command, response)
	}
	return response, nil
}

// upgrade sends a request that podman answers by handing over the
// connection, such as starting an exec session, and returns the connection.
func (s *Service) upgrade(ctx context.Context, pool, command, path string, body any) (io.ReadWriteCloser, error) {
	request, err := newRequest(ctx, http.MethodPost, path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "tcp")
	response, err := serviceClient(pool).Do(request)
	if err != nil {
		return nil, fmt.Errorf("podman_%s_failed: %w", command, err)
	}
	if response.StatusCode != http.StatusSwitchingProtocols {
		return nil, failure(command, response)
	}
	return response.Body.(io.ReadWriteCloser), nil
}

func failure(command string, response *http.Response) error {
	defer response.Body.Close()
	var failure struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(response.Body).Decode(&failure)
	return fmt.Errorf("podman_%s_failed: %s", command, cmp.Or(failure.Message, response.Status))
}

func (s *Service) send(ctx context.Context, pool, method, path string, body any) (*http.Response, error) {
	request, err := newRequest(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	return serviceClient(pool).Do(request)
}

func newRequest(ctx context.Context, method, path string, body any) (*http.Request, error) {
	payload, raw := body.(io.Reader)
	if body != nil && !raw {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = bytes.NewReader(data)
	}
	target := apiURL + path
	if strings.HasPrefix(path, podmanURL) {
		target = path
	}
	request, err := http.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		return nil, err
	}
	if raw {
		request.Header.Set("Content-Type", "application/x-tar")
	} else if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	return request, nil
}

func serviceClient(pool string) *http.Client {
	socket := serviceSocket(pool)
	return &http.Client{Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}}}
}

func (s *Service) startService(ctx context.Context, pool string) error {
	if err := s.ensurePool(ctx, pool); err != nil {
		return err
	}
	s.serviceMu.Lock()
	defer s.serviceMu.Unlock()

	ping := func() bool {
		response, err := s.send(ctx, pool, http.MethodGet, "/_ping", nil)
		if err != nil {
			return false
		}
		response.Body.Close()
		return response.StatusCode == http.StatusOK
	}
	if ping() {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.stopService(pool)
	socket := serviceSocket(pool)
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return err
	}
	_ = os.Remove(socket)
	binary, err := os.Stat(podmanBinary)
	if err != nil {
		return fmt.Errorf("podman_service_failed: %w", err)
	}
	cmd := s.podmanCommand(context.Background(), pool, "system", "service", "--time", "0", "unix://"+socket)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("podman_service_failed: %w", err)
	}
	service := &podmanService{process: cmd.Process, binary: binary, exited: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(service.exited)
	}()
	if s.services == nil {
		s.services = map[string]*podmanService{}
	}
	s.services[pool] = service

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-service.exited:
			return fmt.Errorf("podman_service_failed: %s", cmd.ProcessState)
		case <-ctx.Done():
			return fmt.Errorf("podman_service_failed: %w", ctx.Err())
		case <-ticker.C:
			if ping() {
				return nil
			}
		}
	}
}

// ReleasePool stops the pool's podman service, which keeps the pool's
// container store open, so the pool can be destroyed. The pool is set up
// again if it's used afterwards.
func (s *Service) ReleasePool(pool string) {
	s.poolMu.Lock()
	delete(s.pools, pool)
	s.poolMu.Unlock()
	s.forgetImages(pool)
	s.serviceMu.Lock()
	defer s.serviceMu.Unlock()
	s.stopService(pool)
}

// stopUpgradedService stops the pool's service when podman was upgraded
// under it, so the request starts the new one. The old one can't find its own
// binary anymore, which it names as the exit command of every container and
// exec session it creates, so those fail with "no such file or directory".
func (s *Service) stopUpgradedService(pool string) {
	s.serviceMu.Lock()
	defer s.serviceMu.Unlock()
	service := s.services[pool]
	if service == nil {
		return
	}
	if binary, err := os.Stat(podmanBinary); err == nil && !os.SameFile(binary, service.binary) {
		s.stopService(pool)
	}
}

func (s *Service) stopService(pool string) {
	service := s.services[pool]
	if service == nil {
		return
	}
	delete(s.services, pool)
	_ = service.process.Signal(syscall.SIGTERM)
	select {
	case <-service.exited:
	case <-time.After(10 * time.Second):
		_ = service.process.Kill()
		<-service.exited
	}
}

func serviceSocket(pool string) string {
	return filepath.Join(runDir, pool, "podman.sock")
}

func (s *Service) ensurePool(ctx context.Context, pool string) error {
	backend := networkBackend()
	s.poolMu.Lock()
	defer s.poolMu.Unlock()
	if s.pools[pool] == backend {
		return nil
	}

	if _, err := storagezfs.EnsureContainerNamespace(ctx, s.GZFS, pool); err != nil {
		return err
	}
	images, err := s.GZFS.ZFS.Get(ctx, pool+"/"+containerModels.ImagesDataset, false)
	if err != nil {
		return err
	}
	graphRoot, err := storagezfs.FilesystemMountpoint(images)
	if err != nil {
		return err
	}
	downloads, err := s.downloads(ctx, pool)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(downloads, 0o700); err != nil {
		return err
	}

	poolRun := filepath.Join(runDir, pool)
	network := fmt.Sprintf("network_backend = %q\nnetwork_config_dir = %q\ncni_plugin_dirs = [%q, %q]\n",
		backendCNI, s.path("cni", "net.d"), s.path("cni", "plugins"), cniPlugins)
	if backend == backendNetavark {
		network = fmt.Sprintf("network_backend = %q\nnetwork_config_dir = %q\ndns_bind_port = %d\n",
			backendNetavark, s.path("netavark", "networks"), dnsBindPort)
	}
	containersConf := fmt.Sprintf(`[containers]
log_size_max = 10485760
http_proxy = false

[network]
%s
[engine]
runtime = "ocijail"
tmp_dir = %q
image_copy_tmp_dir = %q
`, network, filepath.Join(poolRun, "libpod"), downloads)
	storageConf := fmt.Sprintf(`[storage]
driver = "zfs"
graphroot = %q
runroot = %q

[storage.options.zfs]
fsname = %q
`, graphRoot, filepath.Join(poolRun, "runroot"), images.Name)

	previous := s.configuredBackend(pool)
	files := map[string]string{
		s.path("pools", pool, "containers.conf"): containersConf,
		s.path("pools", pool, "storage.conf"):    storageConf,
	}
	for name, content := range files {
		if err := writeFile(name, content, 0o600); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(poolRun, 0o700); err != nil {
		return err
	}
	if err := s.writeNetworks(ctx); err != nil {
		return err
	}
	if previous != "" && previous != backend {
		logger.L.Info().Str("pool", pool).Str("from", previous).Str("to", backend).Msg("container_network_backend_changed")
		s.serviceMu.Lock()
		s.stopService(pool)
		s.serviceMu.Unlock()
		s.moveContainers(context.WithoutCancel(ctx), pool)
	}
	if s.pools == nil {
		s.pools = map[string]string{}
	}
	s.pools[pool] = backend
	return nil
}

func (s *Service) configuredBackend(pool string) string {
	data, err := os.ReadFile(s.path("pools", pool, "containers.conf"))
	if err != nil {
		return ""
	}
	for _, backend := range []string{backendCNI, backendNetavark} {
		if strings.Contains(string(data), fmt.Sprintf("network_backend = %q", backend)) {
			return backend
		}
	}
	return ""
}

func (s *Service) moveContainers(ctx context.Context, pool string) {
	var records []containerModels.Container
	if err := s.DB.WithContext(ctx).Where("pool = ? AND network_id IS NOT NULL AND creation_pending = ?", pool, false).
		Find(&records).Error; err != nil {
		logger.L.Error().Err(err).Str("pool", pool).Msg("container_network_backend_move_failed")
		return
	}
	output, err := s.podman(ctx, pool, nil, "ps", "--format", "{{.Names}}")
	if err != nil {
		logger.L.Error().Err(err).Str("pool", pool).Msg("container_network_backend_move_failed")
		return
	}
	running := strings.Fields(output)
	var moving []containerModels.Container
	for _, record := range records {
		if slices.Contains(running, record.RuntimeName()) {
			moving = append(moving, record)
		}
	}
	for _, record := range moving {
		_, err := s.podman(ctx, pool, nil, "stop", "--time", fmt.Sprint(record.StopTimeout), record.RuntimeName())
		if err = s.reap(ctx, record, err); err != nil {
			logger.L.Warn().Err(err).Uint("oc_id", record.OCID).Msg("container_network_backend_move_stop")
		}
	}
	for _, record := range moving {
		if _, err := s.podman(ctx, pool, nil, "start", record.RuntimeName()); err != nil {
			logger.L.Error().Err(err).Uint("oc_id", record.OCID).Msg("container_network_backend_move_start_failed")
		}
		s.changed(record.OCID)
	}
}

func (s *Service) writeShared(ctx context.Context) error {
	registries := `unqualified-search-registries = ["docker.io"]
short-name-mode = "permissive"
`
	policy := `{"default":[{"type":"insecureAcceptAnything"}]}
`
	plugin := func(name string) string {
		return fmt.Sprintf("#!/bin/sh\nPATH=%s:%s exec %s \"$@\"\n", s.path("cni", "shims"), commandPath, filepath.Join(cniPlugins, name))
	}
	sysctl := "#!/bin/sh\n[ \"$*\" = \"net.link.bridge.pfil_member=1\" ] && exit 0\nexec /sbin/sysctl \"$@\"\n"
	dnsmasq := fmt.Sprintf("#!/bin/sh\nexec %s --except-interface='lo*' \"$@\"\n", dnsmasqBinary)

	for name, content := range map[string]string{
		s.path("home", ".config", "containers", "registries.conf"): registries,
		s.path("home", ".config", "containers", "policy.json"):     policy,
	} {
		if err := writeFile(name, content, 0o600); err != nil {
			return err
		}
	}
	for name, content := range map[string]string{
		s.path("cni", "plugins", "bridge"):  plugin("bridge"),
		s.path("cni", "plugins", "dnsname"): plugin("dnsname"),
		s.path("cni", "shims", "sysctl"):    sysctl,
		s.path("cni", "shims", "dnsmasq"):   dnsmasq,
	} {
		if err := writeFile(name, content, 0o700); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(s.path("cni", "net.d"), 0o700); err != nil {
		return err
	}
	return s.writeAuthFile(ctx)
}

func (s *Service) writeAuthFile(ctx context.Context) error {
	var credentials []containerModels.RegistryCredential
	if err := s.DB.WithContext(ctx).Find(&credentials).Error; err != nil {
		return err
	}
	auths := map[string]map[string]string{}
	for _, credential := range credentials {
		token := base64.StdEncoding.EncodeToString([]byte(credential.Username + ":" + credential.Password))
		auths[credential.Registry] = map[string]string{"auth": token}
	}
	data, err := json.Marshal(map[string]any{"auths": auths})
	if err != nil {
		return err
	}
	return writeFile(s.path("auth.json"), string(data), 0o600)
}

func writeFile(name, content string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	return utils.AtomicWriteFile(name, []byte(content), mode)
}
