// FastGroups: an open-source, WhatsApp-style group chat demo (Go + templ + htmx + SQLite).
// Demo deployments use synthetic data only.
package main

import (
	"context"
	_ "embed"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"
)

//go:embed VERSION
var versionFile string

// Version returns semver and release date from the VERSION file.
func Version() (string, string) {
	lines := strings.Split(strings.TrimSpace(versionFile), "\n")
	v, d := "0.0.0", ""
	if len(lines) > 0 {
		v = strings.TrimSpace(lines[0])
	}
	if len(lines) > 1 {
		d = strings.TrimSpace(lines[1])
	}
	return v, d
}

func VersionLabel() string {
	v, d := Version()
	if d == "" {
		return "v" + v
	}
	return "v" + v + " · " + d
}

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func main() {
	health := flag.Bool("healthcheck", false, "probe /healthz and exit (for Docker HEALTHCHECK)")
	flag.Parse()
	addr := env("ADDR", ":"+env("PORT", "8080"))
	if *health {
		host := addr
		if strings.HasPrefix(host, ":") {
			host = "127.0.0.1" + host
		}
		c := http.Client{Timeout: 3 * time.Second}
		r, err := c.Get("http://" + host + "/healthz")
		if err != nil || r.StatusCode != 200 {
			os.Exit(1)
		}
		os.Exit(0)
	}
	dataDir := env("DATA_DIR", "./data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		log.Fatal(err)
	}
	dbPath := env("FASTGROUPS_DB", filepath.Join(dataDir, "fastgroups.sqlite"))
	mediaDir := env("MEDIA_DIR", filepath.Join(dataDir, "media"))
	st, err := OpenStore(dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	if st.Empty() && env("FASTGROUPS_SEED", "1") != "0" {
		log.Printf("seeding synthetic demo data into %s", dbPath)
		if err := Seed(st, mediaDir); err != nil {
			log.Fatal(err)
		}
	}
	app, err := NewApp(st, mediaDir, sessionSecret(dataDir))
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Addr: addr, Handler: app.Routes(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		log.Printf("FastGroups %s listening on %s (db %s)", VersionLabel(), addr, dbPath)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	app.broker.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

// sessionSecret uses SESSION_SECRET, else a random secret persisted next to the database
// so sessions survive redeploys when /data is a volume.
func sessionSecret(dataDir string) []byte {
	if s := os.Getenv("SESSION_SECRET"); len(s) >= 16 {
		return []byte(s)
	}
	p := filepath.Join(dataDir, ".session_secret")
	if b, err := os.ReadFile(p); err == nil && len(b) >= 32 {
		return b
	}
	b := randomBytes(32)
	_ = os.WriteFile(p, b, 0o600)
	return b
}
