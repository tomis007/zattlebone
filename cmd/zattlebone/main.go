// Zattlebone is a multiplayer wireframe tank game served over SSH. Players
// need no program of their own: ssh NAME@host -p 2222 puts them in the game.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
	"zattlebone/internal/game"
	"zattlebone/internal/logfile"
	"zattlebone/internal/scores"
	"zattlebone/internal/server"
)

func main() {
	addr := flag.String("addr", ":2222", "address to listen on")
	keyPath := flag.String("key", "", "host key file (default: in your config folder, made on first run)")
	logPath := flag.String("log", "", "log file (default: zattlebone.log in your config folder)")
	fps := flag.Int("fps", 30, "frames per second")
	mode := flag.String("mode", "ffa", "ffa (everyone for themselves), teams, coop (players against CPUs), ctf (capture the flag) or hill (hold the hill)")
	win := flag.Int("win", -1, "to win a round: kills (10; doubled for teams and coop), captures in ctf (3) or seconds in hill (60); 0 never ends")
	arena := flag.String("arena", "", "always play in valley, canyon, city or ring (default: a new one each round)")
	stats := flag.Bool("stats", true, "keep players' records by their SSH keys")
	admins := flag.String("admins", "", "file of public keys that may give admin commands (default: admins in your config folder)")
	cpu := flag.String("cpu", "adaptive", "CPU skill: easy, normal, hard, or adaptive")
	idle := flag.Duration("idle", time.Minute, "remove players after this long without a key; 0 never does")
	perIP := flag.Int("per-ip", 4, "players allowed from one address; 0 for no limit")
	players := flag.String("players", "", "file of public keys; if given, only they and admins may play")
	rate := flag.Int("rate", 0, "most kilobytes a second to send to each player, for less traffic at fewer frames; 0 for no limit")
	data := flag.String("data", "", "high score and record file (default: scores.json in your config folder)")
	flag.Parse()
	if *win < 0 {
		*win = game.DefaultWin(*mode)
	}
	opt := server.Options{Keys: *stats, Admins: *admins, Players: *players, Rate: max(0, *rate) * 1000,
		FPS: max(10, min(*fps, 60)), Idle: *idle, PerIP: *perIP, Rules: game.Rules{Mode: *mode, CPU: *cpu, Win: *win, Arena: *arena}}
	if err := serve(*addr, *keyPath, *logPath, *data, opt); err != nil {
		fmt.Fprintln(os.Stderr, "zattlebone:", err)
		os.Exit(1)
	}
}

func serve(addr, keyPath, logPath, dataPath string, opt server.Options) error {
	if err := opt.Rules.Check(); err != nil {
		return err
	}
	if opt.Players != "" {
		if !opt.Keys {
			return errors.New("-players needs -stats, which asks for keys")
		}
		if _, err := os.ReadFile(opt.Players); err != nil {
			return err
		}
	}
	if keyPath == "" || logPath == "" || dataPath == "" || opt.Admins == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		if keyPath == "" {
			keyPath = filepath.Join(dir, "zattlebone", "host_ed25519")
		}
		if logPath == "" {
			logPath = filepath.Join(dir, "zattlebone", "zattlebone.log")
		}
		if opt.Admins == "" {
			opt.Admins = filepath.Join(dir, "zattlebone", "admins")
		}
		if dataPath == "" {
			dataPath = filepath.Join(dir, "zattlebone", "scores.json")
		}
	}
	key, err := server.LoadHostKey(keyPath)
	if err != nil {
		return err
	}
	store, err := scores.Open(dataPath)
	if err != nil {
		return fmt.Errorf("%s: %w", dataPath, err)
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	file, err := logfile.Open(logPath)
	if err != nil {
		return err
	}
	defer file.Close()
	// The file comes first: a closed terminal must not stop it being written.
	log := slog.New(slog.NewTextHandler(io.MultiWriter(file, os.Stdout), nil))
	if store.Moved != "" {
		log.Error("the scores could not be read, so they start empty", "moved to", store.Moved)
	}
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // as nohup does
		signals = append(signals, syscall.SIGHUP) // the terminal was closed
	}
	ctx, stop := signal.NotifyContext(context.Background(), signals...)
	defer stop()
	printJoin(l.Addr().(*net.TCPAddr))
	fmt.Println("Logging to", logPath)
	log.Info("server started", "addr", l.Addr().String(), "mode", opt.Rules.Mode, "win", opt.Rules.Win, "cpu", opt.Rules.CPU)
	defer log.Info("server stopped")
	return server.New(key, opt, store, log).Serve(ctx, l)
}

func printJoin(a *net.TCPAddr) {
	fmt.Println("Zattlebone is running. Join from a terminal, using any name you like:")
	if !a.IP.IsUnspecified() {
		fmt.Printf("  ssh NAME@%s -p %d\n", a.IP, a.Port)
	} else {
		fmt.Printf("  ssh NAME@localhost -p %d\n", a.Port)
		addrs, _ := net.InterfaceAddrs()
		for _, x := range addrs {
			if n, ok := x.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsGlobalUnicast() {
				fmt.Printf("  ssh NAME@%s -p %d\n", n.IP, a.Port)
			}
		}
	}
	fmt.Println("Ctrl+C stops the server.")
}
