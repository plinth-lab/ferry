package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"ferry/internal/tunnel"
)

var version = "0.2.0"

func main() {
	controlAddr := flag.String("control", ":19443", "Control plane listen address (TCP or TLS)")
	httpAddr := flag.String("http", ":18080", "HTTP ingress listen address (empty to disable HTTP tunnels)")
	baseDomain := flag.String("domain", "tunnel.local", "Base domain for HTTP subdomain routing (e.g. tunnel.example.com)")
	publicHost := flag.String("public-host", "", "Public hostname/IP shown in TCP public_addr (defaults to --domain)")
	token := flag.String("token", "", "Shared HMAC auth token (or set FERRY_RELAY_TOKEN env)")
	tlsCert := flag.String("tls-cert", "", "Optional TLS certificate file for control plane")
	tlsKey := flag.String("tls-key", "", "Optional TLS private key file for control plane")
	tcpRange := flag.String("tcp-range", "", "Optional allowed explicit TCP port range, e.g. 20000-29999")
	showVer := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVer {
		fmt.Printf("ferry-relay v%s\n", version)
		return
	}

	authToken := strings.TrimSpace(*token)
	if authToken == "" {
		authToken = strings.TrimSpace(os.Getenv("FERRY_RELAY_TOKEN"))
	}
	if authToken == "" {
		fmt.Fprintln(os.Stderr, "[error] missing auth token: pass --token <secret> or set FERRY_RELAY_TOKEN")
		os.Exit(2)
	}

	var minPort, maxPort int
	if tr := strings.TrimSpace(*tcpRange); tr != "" {
		parts := strings.Split(tr, "-")
		if len(parts) != 2 {
			fmt.Fprintf(os.Stderr, "[error] invalid --tcp-range %q (expected min-max)\n", tr)
			os.Exit(2)
		}
		var err1, err2 error
		minPort, err1 = strconv.Atoi(strings.TrimSpace(parts[0]))
		maxPort, err2 = strconv.Atoi(strings.TrimSpace(parts[1]))
		if err1 != nil || err2 != nil || minPort < 1 || maxPort > 65535 || minPort > maxPort {
			fmt.Fprintf(os.Stderr, "[error] invalid --tcp-range %q\n", tr)
			os.Exit(2)
		}
	}

	srv, err := tunnel.NewRelayServer(tunnel.RelayConfig{
		ControlAddr: *controlAddr,
		HTTPAddr:    *httpAddr,
		PublicHost:  *publicHost,
		BaseDomain:  *baseDomain,
		Token:       authToken,
		TLSCertFile: *tlsCert,
		TLSKeyFile:  *tlsKey,
		TCPPortMin:  minPort,
		TCPPortMax:  maxPort,
		Logger: func(format string, args ...any) {
			log.Printf(format, args...)
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "[error] %v\n", err)
		os.Exit(1)
	}
	if err := srv.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "[error] start ferry-relay: %v\n", err)
		os.Exit(1)
	}

	tlsNote := "TCP"
	if *tlsCert != "" {
		tlsNote = "TLS"
	}
	log.Printf("[ferry-relay] v%s started | control(%s)=%s | http=%s | domain=%s",
		version, tlsNote, srv.ControlAddr(), srv.HTTPAddr(), *baseDomain)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	log.Printf("[ferry-relay] received %v, shutting down...", sig)
	_ = srv.Stop()
}
