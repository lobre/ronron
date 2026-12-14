// Ronron: choose the sounds of musical plushes from a web page.
//
// Double-click the program: it starts a small web server on the local
// network, opens the browser, and plushes download their sounds from it
// when they start.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/lobre/ronron/internal/store"
	"github.com/lobre/ronron/internal/web"
)

// DefaultPort is fixed so plushes can remember the address. If it is
// taken, the next free ports are tried; plushes find them via UDP anyway.
const DefaultPort = 8737

func main() {
	var (
		port      = flag.Int("port", DefaultPort, "port HTTP")
		dataDir   = flag.String("data", "", "dossier des données (par défaut : ronron-data à côté du programme)")
		noBrowser = flag.Bool("no-browser", false, "ne pas ouvrir le navigateur")
	)
	flag.Parse()
	log.SetFlags(log.Ltime)

	// Already running? Just open the page.
	if *port == DefaultPort && alreadyRunning(DefaultPort) {
		url := fmt.Sprintf("http://localhost:%d", DefaultPort)
		fmt.Println("Ronron tourne déjà :", url)
		if !*noBrowser {
			openBrowser(url)
		}
		return
	}

	dir := *dataDir
	if dir == "" {
		dir = defaultDataDir()
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	st, err := store.Open(dir)
	if err != nil {
		fatal("impossible d'ouvrir les données : %v", err)
	}

	ln, actual, err := listen(*port)
	if err != nil {
		fatal("impossible de démarrer le serveur : %v", err)
	}
	srv, err := web.New(st, actual)
	if err != nil {
		fatal("%v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	srv.StartDiscovery(ctx)

	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		hs.Shutdown(shut)
	}()

	url := fmt.Sprintf("http://localhost:%d", actual)
	fmt.Println()
	fmt.Println("  🧸 Ronron est lancé.")
	fmt.Println()
	fmt.Println("  Ouvrez", url, "dans votre navigateur.")
	fmt.Println("  Laissez cette fenêtre ouverte pendant que les peluches se mettent à jour.")
	fmt.Println("  Pour arrêter Ronron, fermez cette fenêtre.")
	fmt.Println()
	fmt.Println("  Données :", dir)
	fmt.Println()
	if !*noBrowser {
		go openBrowser(url)
	}
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fatal("%v", err)
	}
}

func listen(port int) (net.Listener, int, error) {
	var lastErr error
	for p := port; p < port+20; p++ {
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", p))
		if err == nil {
			return ln, p, nil
		}
		lastErr = err
	}
	return nil, 0, lastErr
}

func alreadyRunning(port int) bool {
	c := http.Client{Timeout: 500 * time.Millisecond}
	resp, err := c.Get(fmt.Sprintf("http://localhost:%d/api/ping", port))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b := make([]byte, 6)
	n, _ := resp.Body.Read(b)
	return string(b[:n]) == "ronron"
}

// defaultDataDir is "ronron-data" next to the executable, or in the current
// directory when run with "go run" (the executable is then in a temp dir).
func defaultDataDir() string {
	exe, err := os.Executable()
	if err == nil {
		exe, _ = filepath.EvalSymlinks(exe)
		d := filepath.Dir(exe)
		if !strings.HasPrefix(d, os.TempDir()) && !strings.Contains(d, "go-build") {
			return filepath.Join(d, "ronron-data")
		}
	}
	wd, _ := os.Getwd()
	return filepath.Join(wd, "ronron-data")
}

func openBrowser(url string) {
	time.Sleep(300 * time.Millisecond)
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("ouvrez %s dans votre navigateur", url)
		return
	}
	go cmd.Wait()
}

// fatal prints the error and, on Windows, waits so the console window does
// not vanish before it can be read.
func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "\n  Erreur : "+format+"\n\n", args...)
	if runtime.GOOS == "windows" {
		fmt.Fprintln(os.Stderr, "  Appuyez sur Entrée pour fermer.")
		fmt.Scanln()
	}
	os.Exit(1)
}
