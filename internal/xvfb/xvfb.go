// Package xvfb stellt ein (unsichtbares) X-Display bereit.
package xvfb

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

// Setup liefert ein X-Display: "current" ($DISPLAY) oder "xvfb" (unsichtbar, eigener Xvfb).
// stop beendet einen gestarteten Xvfb.
func Setup(mode string) (string, func(), error) {
	switch mode {
	case "current":
		d := os.Getenv("DISPLAY")
		if d == "" {
			return "", nil, errors.New("DISPLAY ist nicht gesetzt")
		}
		return d, func() {}, nil
	case "xvfb", "":
		bin, err := exec.LookPath("Xvfb")
		if err != nil {
			return "", nil, errors.New("Xvfb nicht installiert (sudo apt install xvfb) — oder --display current verwenden (Fenster erscheint kurz)")
		}
		for n := 90; n < 110; n++ {
			if _, err := os.Stat(fmt.Sprintf("/tmp/.X11-unix/X%d", n)); err == nil {
				continue
			}
			d := fmt.Sprintf(":%d", n)
			cmd := exec.Command(bin, d, "-screen", "0", "1920x1080x24", "-nolisten", "tcp")
			if err := cmd.Start(); err != nil {
				return "", nil, err
			}
			// Warten, bis der Socket existiert.
			sock := fmt.Sprintf("/tmp/.X11-unix/X%d", n)
			for i := 0; i < 50; i++ {
				if _, err := os.Stat(sock); err == nil {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			return d, func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }, nil
		}
		return "", nil, errors.New("kein freies X-Display für Xvfb gefunden")
	default:
		return "", nil, fmt.Errorf("unbekannter Display-Modus %q", mode)
	}
}
