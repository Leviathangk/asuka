package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/asuka/internal/progress"
)

// keepReverse keeps the device serial's port reaching this computer's
// while asuka dev runs (adb reverse tcp:port tcp:port), which is how the
// player finds asuka dev. adb forgets a device's reverse forwards each
// time its connection to the device is made again: an emulator settling
// after it boots, adbd restarting (adb root), adb reconnect, a cable
// plugged in again, the adb server started again. A player that dials
// after that (the app relaunched from the launcher) would never reach
// asuka dev, and with no module it shows nothing. So asuka dev follows
// adb's list of devices (the adb server's host:track-devices) and makes
// the forward again each time the device is back. stop ends it.
func keepReverse(tc *androidToolchain, serial, port string) (stop func()) {
	return followAdb(adbServerAddr(), serial, func() {
		out, err := exec.Command(tc.adb, "-s", serial, "reverse", "tcp:"+port, "tcp:"+port).CombinedOutput()
		if err != nil {
			fmt.Fprintf(progress.Stderr, "asuka: adb reverse on %s: %v %s\n", serial, err, strings.TrimSpace(string(out)))
		} else if tc.verbose {
			fmt.Fprintf(progress.Stderr, "+ adb -s %s reverse tcp:%s tcp:%s (the device is back)\n", serial, port, port)
		}
	}, func() { exec.Command(tc.adb, "start-server").Run() })
}

// adbServerAddr is where the adb server listens: adb's own variables, or
// its default.
func adbServerAddr() string {
	host, port := os.Getenv("ANDROID_ADB_SERVER_ADDRESS"), os.Getenv("ANDROID_ADB_SERVER_PORT")
	if host == "" {
		host = "127.0.0.1"
	}
	if _, err := strconv.Atoi(port); err != nil {
		port = "5037"
	}
	return net.JoinHostPort(host, port)
}

// followAdb follows the adb server at addr's list of devices, calling
// back each time serial is connected ("device") after it wasn't, the
// first list included. When the server goes (it's restarted), the
// device's forwards went with it: start starts one, and following
// begins again, a second later. The returned stop ends it.
func followAdb(addr, serial string, back, start func()) (stop func()) {
	var mu sync.Mutex
	var conn net.Conn
	stopped := false
	done := make(chan struct{})
	go func() {
		for {
			c, err := net.Dial("tcp", addr)
			mu.Lock()
			if stopped {
				mu.Unlock()
				if c != nil {
					c.Close()
				}
				return
			}
			conn = c
			mu.Unlock()
			if err == nil {
				followDevices(c, serial, back)
				c.Close()
			} else if start != nil {
				start()
			}
			select {
			case <-done:
				return
			case <-time.After(time.Second):
			}
		}
	}()
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if stopped {
			return
		}
		stopped = true
		close(done)
		if conn != nil {
			conn.Close()
		}
	}
}

// followDevices asks the adb server on c for its devices as they change
// (host:track-devices: a list, then one each time it changes, each a
// length in four hex digits and "serial\tstate" lines) and calls back
// each time serial is "device" in a list after one where it wasn't (or
// the first). It returns as the connection ends.
func followDevices(c io.ReadWriter, serial string, back func()) error {
	req := "host:track-devices"
	if _, err := fmt.Fprintf(c, "%04x%s", len(req), req); err != nil {
		return err
	}
	r := bufio.NewReader(c)
	var status [4]byte
	if _, err := io.ReadFull(r, status[:]); err != nil {
		return err
	}
	if string(status[:]) != "OKAY" {
		return fmt.Errorf("adb: track-devices: %s", status[:])
	}
	return readDeviceLists(r, serial, back)
}

// readDeviceLists reads track-devices' lists from r, calling back each
// time serial becomes connected.
func readDeviceLists(r io.Reader, serial string, back func()) error {
	online := false
	var size [4]byte
	for {
		if _, err := io.ReadFull(r, size[:]); err != nil {
			return err
		}
		n, err := strconv.ParseUint(string(size[:]), 16, 32)
		if err != nil {
			return fmt.Errorf("adb: a bad device list: %q", size[:])
		}
		list := make([]byte, n)
		if _, err := io.ReadFull(r, list); err != nil {
			return err
		}
		now := false
		for _, line := range strings.Split(string(list), "\n") {
			if s, state, ok := strings.Cut(line, "\t"); ok && s == serial {
				now = strings.TrimSpace(state) == "device"
			}
		}
		if now && !online {
			back()
		}
		online = now
	}
}
