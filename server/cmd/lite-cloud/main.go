// Command lite-cloud is a small file server: JSON API, chunked uploads,
// share links, WebDAV and a web UI over a plain folder.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"github.com/3ig/lite-cloud/server/internal/config"
	"github.com/3ig/lite-cloud/server/internal/files"
	"github.com/3ig/lite-cloud/server/internal/server"
	"github.com/3ig/lite-cloud/server/internal/store"
)

const usage = `lite-cloud - a small file server

Usage:
  lite-cloud [-config FILE] serve
  lite-cloud [-config FILE] user add <name>        create a user (asks for a password)
  lite-cloud [-config FILE] user passwd <name>     reset a password (signs out web sessions)
  lite-cloud [-config FILE] user list
  lite-cloud [-config FILE] user delete <name>
  lite-cloud version

The password is read from the terminal, or from stdin when it is not a
terminal (for scripts: echo "$PW" | lite-cloud user add alice).

Every config key can also be set with an environment variable, which wins over
the file: data_root is LITE_CLOUD_DATA_ROOT, base_url is LITE_CLOUD_BASE_URL,
trusted_proxies is a comma-separated LITE_CLOUD_TRUSTED_PROXIES, and so on.
The config file may be left out entirely when the environment sets everything.

Flags:
`

func main() {
	cfgPath := flag.String("config", envOr("LITE_CLOUD_CONFIG", "/etc/lite-cloud/config.toml"), "config file")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage); flag.PrintDefaults() }
	flag.Parse()
	args := flag.Args()
	if len(args) == 0 {
		flag.Usage()
		os.Exit(2)
	}
	var err error
	switch args[0] {
	case "version":
		fmt.Println("lite-cloud", server.Version)
		return
	case "serve":
		err = serve(*cfgPath)
	case "user":
		err = userCmd(*cfgPath, args[1:])
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func serve(cfgPath string) error {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	if err := cfg.EnsureDirs(); err != nil {
		return err
	}
	st, err := store.Open(cfg.StateDir)
	if err != nil {
		return err
	}
	defer st.Close()
	if users, err := st.ListUsers(); err == nil && len(users) == 0 {
		log.Warn("no users yet: create one with `lite-cloud user add <name>`")
	}
	fsys, err := files.New(cfg.DataRoot, cfg.TrashDir, cfg.UploadDir, time.Duration(cfg.TrashDays)*24*time.Hour)
	if err != nil {
		return err
	}
	defer fsys.Close()
	for _, w := range fsys.SameDeviceWarnings() {
		log.Warn(w)
	}
	srv, err := server.New(cfg, st, fsys, log)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go srv.Janitor(ctx)
	go srv.UpdateChecker(ctx)

	hs := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		// No Read/WriteTimeout: chunks over slow mobile links and long
		// video streams must not be cut off.
	}
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	ff := srv.FFmpeg()
	if ff == "" {
		ff = "not found (no video thumbnails)"
	}
	log.Info("lite-cloud started", "version", server.Version, "listen", cfg.Listen, "data_root", cfg.DataRoot,
		"base_url", cfg.BaseURL, "ffmpeg", ff)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := hs.Shutdown(sctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func userCmd(cfgPath string, args []string) error {
	if len(args) == 0 {
		return errors.New("user: expected add, passwd, list or delete")
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.StateDir, 0o750); err != nil {
		return err
	}
	st, err := store.Open(cfg.StateDir)
	if err != nil {
		return err
	}
	defer st.Close()
	need := func() (string, error) {
		if len(args) != 2 {
			return "", fmt.Errorf("user %s: expected a user name", args[0])
		}
		return args[1], nil
	}
	switch args[0] {
	case "add":
		name, err := need()
		if err != nil {
			return err
		}
		pw, err := readPassword()
		if err != nil {
			return err
		}
		if _, err := st.CreateUser(name, pw); err != nil {
			return err
		}
		fmt.Println("created user", name)
	case "passwd":
		name, err := need()
		if err != nil {
			return err
		}
		pw, err := readPassword()
		if err != nil {
			return err
		}
		if err := st.SetPassword(name, pw); err != nil {
			return err
		}
		fmt.Println("password changed for", name, "(web sessions signed out; app tokens kept)")
	case "delete":
		name, err := need()
		if err != nil {
			return err
		}
		if err := st.DeleteUser(name); err != nil {
			return err
		}
		fmt.Println("deleted user", name)
	case "list":
		users, err := st.ListUsers()
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tUSER\tCREATED")
		for _, u := range users {
			fmt.Fprintf(tw, "%d\t%s\t%s\n", u.ID, u.Username, u.CreatedAt.Format(time.RFC3339))
		}
		tw.Flush()
	default:
		return fmt.Errorf("user: unknown command %q", args[0])
	}
	return nil
}

func readPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && !(errors.Is(err, io.EOF) && line != "") {
			return "", errors.New("no password on stdin")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	fmt.Fprint(os.Stderr, "Password: ")
	a, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	fmt.Fprint(os.Stderr, "Repeat password: ")
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	if string(a) != string(b) {
		return "", errors.New("passwords do not match")
	}
	return string(a), nil
}
