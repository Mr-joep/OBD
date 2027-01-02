// Readertest finds out what an OBD reader on a COM port can do, and writes it
// to a text file. It is for readers that do not work well with the app:
//
//	go build -o "$env:TEMP\OBD-reader-test.exe" ./tools/readertest
//
// It only reads: the questions to the car are the fixed ones in test.go and those
// of the app, which pass the same read-only list. The VIN is hidden in the file.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"go.bug.st/serial"

	"canmon/internal/about"
	"canmon/internal/adapter"
)

func main() {
	keys := bufio.NewReader(os.Stdin)
	if err := run(keys); err != nil {
		fmt.Println("\nThis did not work:", err)
	}
	fmt.Print("\nPress Enter to close.")
	keys.ReadString('\n')
}

type choice struct {
	port, name string
	bauds      []int
}

// choices lists everything that has a COM port.
func choices() ([]choice, error) {
	var out []choice
	seen := map[string]bool{}
	add := func(port, name string, bauds ...int) {
		if !seen[port] {
			seen[port] = true
			out = append(out, choice{port, name, bauds})
		}
	}
	list, err1 := adapter.List()
	for _, x := range list {
		switch kind, port, _ := strings.Cut(x.ID, ":"); kind {
		case "elm-bt":
			add(port, x.Name, 38400) // Bluetooth has no real speed
		case "elm-usb":
			add(port, port+" (USB)", 38400, 115200, 9600, 500000)
		case "slcan":
			add(port, x.Name, 115200)
		}
	}
	ports, err2 := serial.GetPortsList()
	for _, p := range ports {
		add(p, p+" (other port)", 38400, 115200, 9600)
	}
	return out, errors.Join(err1, err2)
}

func run(keys *bufio.Reader) error {
	fmt.Println("OBD reader test, for", about.Name)
	fmt.Println("\nThis test finds out what your OBD reader can do. It only reads, it changes nothing in the car.")
	fmt.Println("\n  1. Put the reader in the car and switch the ignition on. The car must stand still.")
	fmt.Println("  2. Bluetooth: pair the reader in Windows first.")
	fmt.Println("  3. Close", about.Name, "and other programs or phone apps that use the reader.")
	fmt.Println()
	list, err := choices()
	if len(list) == 0 {
		return errors.Join(errors.New("no reader found. Is it paired, or is the cable plugged in? Readers with Wi-Fi, and some with Bluetooth LE, have no COM port; those cannot be tested this way"), err)
	}
	for i, c := range list {
		fmt.Printf("  %d = %s\n", i+1, c.name)
	}
	var c choice
	for c.port == "" {
		fmt.Print("\nWhich one is the reader? Type the number and press Enter: ")
		s, err := keys.ReadString('\n')
		if n, e := strconv.Atoi(strings.TrimSpace(s)); e == nil && n >= 1 && n <= len(list) {
			c = list[n-1]
		} else if err != nil {
			return errors.New("nothing was chosen")
		}
	}
	fmt.Println("\nTesting. This takes about three minutes.")
	rep := &report{}
	rep.line("OBD reader test of %s, %s %s", time.Now().Format("2006-01-02 15:04"), about.Name, about.Version)
	rep.line("Reader: %s", c.name)
	open := func(baud int) (io.ReadWriteCloser, error) {
		p, err := serial.Open(c.port, &serial.Mode{BaudRate: baud})
		if err != nil {
			return nil, err
		}
		if err := p.SetReadTimeout(50 * time.Millisecond); err != nil {
			p.Close()
			return nil, err
		}
		return p, nil
	}
	test(rep, c.bauds, open, func(s string) { fmt.Println("  -", s) })
	path, err := save(rep.text())
	if err != nil {
		return err
	}
	fmt.Println("\n" + rep.summary())
	fmt.Println("Done. Please send this file:\n\n  " + path)
	return nil
}

// save writes next to the program, or in the home folder if that is not allowed.
func save(text string) (string, error) {
	name := "OBD reader test " + time.Now().Format("2006-01-02 15.04.05") + ".txt"
	var dirs []string
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(exe))
	}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, home)
	}
	var last error
	for _, dir := range append(dirs, os.TempDir()) {
		path := filepath.Join(dir, name)
		if last = os.WriteFile(path, []byte("\ufeff"+strings.ReplaceAll(text, "\n", "\r\n")), 0o600); last == nil {
			return path, nil
		}
	}
	return "", last
}
