package main

// ddsonic (#274, Omakase IV §17.3): update-check run as a shell runs it,
// against a synthetic GitHub on loopback. The executable is built with a
// development version and reaches "api.github.com" only through the proxy
// its environment names, which is this test's listener: it answers itself
// and connects nowhere. The executable trusts only the test's CA.

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/internal/appdir"
)

// loopbackGitHub is an HTTPS proxy on loopback that plays api.github.com.
type loopbackGitHub struct {
	ln      net.Listener
	tls     *tls.Config
	caFile  string
	refuse  bool // answer CONNECT with 502
	mu      sync.Mutex
	tunnels []string // CONNECT targets
	gets    []*http.Request
}

func newLoopbackGitHub(t *testing.T) *loopbackGitHub {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "update-check test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(caDER)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leafDER, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(2), DNSNames: []string{"api.github.com"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature,
	}, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &loopbackGitHub{
		ln:     ln,
		tls:    &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leafDER}, PrivateKey: key}}},
		caFile: caFile,
	}
	t.Cleanup(func() { _ = ln.Close() })
	go g.serve()
	return g
}

func (g *loopbackGitHub) serve() {
	for {
		conn, err := g.ln.Accept()
		if err != nil {
			return
		}
		go g.handle(conn)
	}
}

func (g *loopbackGitHub) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	req, err := http.ReadRequest(bufio.NewReader(conn))
	if err != nil {
		return
	}
	g.mu.Lock()
	g.tunnels = append(g.tunnels, req.Method+" "+req.Host)
	refuse := g.refuse
	g.mu.Unlock()
	if req.Method != http.MethodConnect || req.Host != "api.github.com:443" || refuse {
		_, _ = conn.Write([]byte("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n"))
		return
	}
	_, _ = conn.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
	tc := tls.Server(conn, g.tls)
	get, err := http.ReadRequest(bufio.NewReader(tc))
	if err != nil {
		return
	}
	g.mu.Lock()
	g.gets = append(g.gets, get)
	g.mu.Unlock()
	body := `{"tag_name":"v1.3.0","prerelease":false,"draft":false}`
	fmt.Fprintf(tc, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), body)
}

func (g *loopbackGitHub) seen() (tunnels []string, gets []*http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.tunnels...), append([]*http.Request(nil), g.gets...)
}

// runWithProxy runs bin with the proxy and CA of g and nothing else
// inherited but PATH.
func runWithProxy(t *testing.T, bin, configDir string, g *loopbackGitHub, args ...string) (stdout, stderr string, exit int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + t.TempDir(),
		appdir.ConfigDirEnv + "=" + configDir,
		"HTTPS_PROXY=http://" + g.ln.Addr().String(),
		"SSL_CERT_FILE=" + g.caFile,
		"SSL_CERT_DIR=" + t.TempDir(),
	}
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		exit = exitErr.ExitCode()
	default:
		t.Fatalf("%v: %v", args, err)
	}
	return out.String(), errOut.String(), exit
}

func TestUpdateCheckExecutable(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the executable")
	}
	const devVersion = "v1.2.0-56-g1a2b3c4"
	bin := filepath.Join(t.TempDir(), appdir.Name)
	if out, err := exec.Command("go", "build", "-ldflags", "-X main.version="+devVersion, "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	configDir := shortConfigDir(t)
	g := newLoopbackGitHub(t)

	// Help, completion: offered, and nothing is sent.
	help, _, exit := runWithProxy(t, bin, configDir, g, "--help")
	if exit != 0 || !strings.Contains(help, "update-check") {
		t.Errorf("--help, exit %d, lacks update-check:\n%s", exit, help)
	}
	own, _, exit := runWithProxy(t, bin, configDir, g, "update-check", "--help")
	if exit != 0 || !strings.Contains(own, "nothing is\n") && !strings.Contains(own, "installs nothing") {
		t.Errorf("update-check --help, exit %d:\n%s", exit, own)
	}
	completion, _, exit := runWithProxy(t, bin, configDir, g, "--generate-shell-completion")
	offered := map[string]bool{}
	for _, line := range strings.Split(completion, "\n") {
		name, _, _ := strings.Cut(line, ":")
		offered[name] = true
	}
	for _, want := range []string{"update-check", "status", "theme", "vis", "setup", "spotify", "remote", "volume", "playlist", "history"} {
		if exit != 0 || !offered[want] {
			t.Errorf("completion (exit %d) lacks %q:\n%s", exit, want, completion)
		}
	}
	if tunnels, _ := g.seen(); len(tunnels) != 0 {
		t.Fatalf("help or completion sent %q", tunnels)
	}

	// A check: one tunnel to api.github.com, one GET, exit 0.
	out, stderr, exit := runWithProxy(t, bin, configDir, g, "update-check")
	want := "This is a development build, 56 commits after v1.2.0 (" + devVersion + "). ddsonic v1.3.0 is available: https://github.com/DaphnisDuck/ddsonic/releases/tag/v1.3.0\n"
	if exit != 0 || out != want {
		t.Errorf("update-check: exit %d\nstdout %q\nwant   %q\nstderr %q", exit, out, want, stderr)
	}
	tunnels, gets := g.seen()
	if len(tunnels) != 1 || tunnels[0] != "CONNECT api.github.com:443" || len(gets) != 1 {
		t.Fatalf("tunnels %q, %d GETs; want one CONNECT api.github.com:443 and one GET", tunnels, len(gets))
	}
	get := gets[0]
	if get.Method != "GET" || get.URL.Path != "/repos/DaphnisDuck/ddsonic/releases/latest" || get.URL.RawQuery != "" {
		t.Errorf("request %s %s", get.Method, get.URL)
	}
	if ua := get.Header.Get("User-Agent"); ua != "ddsonic/1.2.0-56-g1a2b3c4 (https://github.com/DaphnisDuck/ddsonic)" {
		t.Errorf("User-Agent %q", ua)
	}
	for _, h := range []string{"Authorization", "Cookie"} {
		if get.Header.Get(h) != "" {
			t.Errorf("request carries %s", h)
		}
	}

	// Unreachable: a real failure exit, saying so, after one attempt.
	g.mu.Lock()
	g.refuse = true
	g.mu.Unlock()
	out, stderr, exit = runWithProxy(t, bin, configDir, g, "update-check")
	if exit != 1 || out != "" || !strings.HasPrefix(stderr, "could not reach GitHub to check for updates: ") {
		t.Errorf("refused: exit %d, stdout %q, stderr %q", exit, out, stderr)
	}
	if tunnels, _ := g.seen(); len(tunnels) != 2 {
		t.Errorf("tunnels %q, want one more", tunnels)
	}

	// Arguments: refused before anything is sent.
	_, stderr, exit = runWithProxy(t, bin, configDir, g, "update-check", "now")
	if exit != 1 || !strings.Contains(stderr, "usage: ddsonic update-check") {
		t.Errorf("update-check now: exit %d, stderr %q", exit, stderr)
	}
	if tunnels, _ := g.seen(); len(tunnels) != 2 {
		t.Errorf("an argument was refused after sending: %q", tunnels)
	}
}
