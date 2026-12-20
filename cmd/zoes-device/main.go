// Command zoes-device shows and drives iOS simulators and Android devices: a page in the browser, or tools for an
// agent over MCP.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/mingo023/zoes-device/android"
	"github.com/mingo023/zoes-device/hub"
	"github.com/mingo023/zoes-device/ios"
	"github.com/mingo023/zoes-device/mcp"
	"github.com/mingo023/zoes-device/server"
	"github.com/mingo023/zoes-device/tools"
)

var version = "dev"

const usage = `zoes-device shows and drives iOS simulators and Android devices.

  zoes-device serve [-addr 127.0.0.1:0]   serve the device page; prints its private address
  zoes-device mcp                         serve agent tools over MCP on stdin/stdout
  zoes-device devices                     list devices as JSON
  zoes-device version
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	h := hub.New(&ios.Backend{Dir: filepath.Join(os.TempDir(), "zoes-device")}, &android.Backend{})
	defer h.Close()
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve(ctx, h, os.Args[2:])
	case "mcp":
		slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
		err = mcp.Serve(ctx, os.Stdin, os.Stdout, tools.Tools(h), version)
	case "devices":
		list, problems := h.List(ctx)
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		err = enc.Encode(map[string]any{"devices": list, "problems": problems})
	case "version":
		fmt.Println(version)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "zoes-device:", err)
		os.Exit(1)
	}
}

func serve(ctx context.Context, h *hub.Hub, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:0", "address to listen on")
	maxBitrate := fs.Int("max-bitrate", 0, "cap on a viewer's bitrate in bits per second (default 10 Mbps)")
	fs.Parse(args)
	cache, _ := os.UserCacheDir()
	srv := server.New(h, server.Options{ShotsDir: filepath.Join(cache, "zoes-device", "shots"), MaxBitrate: *maxBitrate})
	b := make([]byte, 16)
	rand.Read(b)
	prefix := "/" + hex.EncodeToString(b)
	mux := http.NewServeMux()
	mux.Handle(prefix+"/", http.StripPrefix(prefix, srv))
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	fmt.Printf("http://%s%s/\n", ln.Addr(), prefix)
	hs := &http.Server{Handler: mux}
	go func() {
		<-ctx.Done()
		hs.Close()
	}()
	if err := hs.Serve(ln); err != http.ErrServerClosed {
		return err
	}
	return nil
}
