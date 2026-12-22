package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var version = "dev"

type options struct {
	listen      string
	dataDir     string
	baseURL     string
	behindProxy bool
	// trustedProxies limits whose X-Forwarded-For is believed; empty means any
	trustedProxies []netip.Prefix
	firebaseKey    string
	demo           bool
}

func parseOptions(args []string) options {
	flags := flag.NewFlagSet("tossling-server", flag.ExitOnError)
	listen := flags.String("listen", env("TOSSLING_LISTEN", env("TOSSY_LISTEN", ":8090")), "address to listen on (TOSSLING_LISTEN)")
	dataDir := flags.String("data", env("TOSSLING_DATA", env("TOSSY_DATA", "data")), "directory for the database, attachments and settings (TOSSLING_DATA)")
	baseURL := flags.String("base-url", env("TOSSLING_BASE_URL", env("TOSSY_BASE_URL", "")), "public address of the server, e.g. https://tossling.example.com (TOSSLING_BASE_URL)")
	behindProxy := flags.Bool("behind-proxy", env("TOSSLING_BEHIND_PROXY", env("TOSSY_BEHIND_PROXY", "")) == "true", "take the client address from X-Forwarded-For set by a reverse proxy in front (TOSSLING_BEHIND_PROXY=true)")
	trusted := flags.String("trusted-proxies", env("TOSSLING_TRUSTED_PROXIES", ""), "comma-separated addresses or networks of the reverse proxy; with -behind-proxy only their X-Forwarded-For is believed (TOSSLING_TRUSTED_PROXIES)")
	firebaseKey := flags.String("firebase-key", env("TOSSLING_FIREBASE_KEY_FILE", env("TOSSY_FIREBASE_KEY_FILE", "")), "Firebase service account JSON, for instant delivery to the Tossling app (TOSSLING_FIREBASE_KEY_FILE)")
	demo := flags.Bool("demo", env("TOSSLING_DEMO", "") == "true", "a public demo server: files up to 10 MB, rate limits for many guests sharing one token (TOSSLING_DEMO=true)")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: tossling-server [flags]            run the server")
		fmt.Fprintln(flags.Output(), "       tossling-server setup-link [flags] print a new link to the setup page")
		fmt.Fprintln(flags.Output(), "       tossling-server project add <channel> [name] | list | remove <channel> [flags]")
		fmt.Fprintln(flags.Output(), "       tossling-server reader add <name> <channel>… | list | remove <name> [flags]")
		fmt.Fprintln(flags.Output(), "       tossling-server admin-password [flags]  set the password of the web panel (asks, or reads stdin)")
		flags.PrintDefaults()
	}
	_ = flags.Parse(args)
	if *baseURL == "" {
		log.Fatal("-base-url or TOSSLING_BASE_URL is required, e.g. https://tossling.example.com")
	}
	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		log.Fatal(err)
	}
	dir, err := filepath.Abs(*dataDir)
	if err != nil {
		log.Fatal(err)
	}
	proxies, err := parsePrefixes(*trusted)
	if err != nil {
		log.Fatal("-trusted-proxies: ", err)
	}
	return options{listen: *listen, dataDir: dir, baseURL: strings.TrimRight(*baseURL, "/"), behindProxy: *behindProxy, trustedProxies: proxies, firebaseKey: *firebaseKey, demo: *demo}
}

// parsePrefixes reads "192.168.1.3, 10.0.0.0/8": single addresses become /32 or /128.
func parsePrefixes(list string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, item := range strings.Split(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if strings.Contains(item, "/") {
			p, err := netip.ParsePrefix(item)
			if err != nil {
				return nil, err
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(item)
		if err != nil {
			return nil, err
		}
		out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
	}
	return out, nil
}

func main() {
	if err := dropRoot(); err != nil {
		log.Fatal(err)
	}
	if len(os.Args) > 1 && os.Args[1] == "setup-link" {
		opts := parseOptions(os.Args[2:])
		secret, err := newSettingsStore(opts.dataDir).newSetupLink()
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(setupURL(opts.baseURL, secret))
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "admin-password" {
		if err := runAdminPassword(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "project" {
		if err := runProject(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "reader" {
		if err := runReader(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	opts := parseOptions(os.Args[1:])
	lock, err := os.OpenFile(filepath.Join(opts.dataDir, "tossling-server.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		log.Fatal(err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		log.Fatalf("another tossling-server already uses %s", opts.dataDir)
	}
	store := newSettingsStore(opts.dataDir)
	settings, _, err := store.load()
	if err != nil {
		log.Fatal(err)
	}
	if settings.SetupSecret != "" && settings.SetupIssued == 0 {
		if err := store.startSetupClock(); err != nil {
			log.Fatal(err)
		}
	} else if settings.SetupSecret != "" && settings.setupExpired(time.Now()) {
		fmt.Printf("\nThe setup link has expired. A new one: tossling-server setup-link\n\n")
	} else if settings.SetupSecret != "" {
		fmt.Printf("\nFinish the setup on this page (it works for 24 hours):\n\n    %s\n\n", setupURL(opts.baseURL, settings.SetupSecret))
	}

	backend, err := startNtfy(opts, settings)
	if err != nil {
		log.Fatal(err)
	}
	manager, err := openUserManager(opts.dataDir)
	if err != nil {
		log.Fatal(err)
	}
	if kept, err := keepRoomTokens(manager); err != nil {
		log.Printf("room tokens: %v", err)
	} else if kept > 0 {
		log.Printf("room tokens: %d no longer expire", kept)
	}
	service := newServiceOverSocket(manager, backend.socket, opts, settings.Token)
	server := &http.Server{
		Addr:              opts.listen,
		Handler:           newFrontend(backend.socket, opts, store, service),
		ReadHeaderTimeout: 30 * time.Second,
	}
	go func() {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
		backend.stop()
	}()
	go service.adoptBaseURL()
	log.Printf("tossling-server %s on %s, data in %s", version, opts.listen, opts.dataDir)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func setupURL(baseURL, secret string) string {
	return baseURL + "/setup/" + secret
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
