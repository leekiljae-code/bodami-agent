package main

import (
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
)

const serverURL = "wss://bodami.thevr.co.kr"

func hideConsole() {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	getConsoleWindow := kernel32.NewProc("GetConsoleWindow")
	user32 := syscall.NewLazyDLL("user32.dll")
	showWindow := user32.NewProc("ShowWindow")
	hwnd, _, _ := getConsoleWindow.Call()
	if hwnd != 0 {
		showWindow.Call(hwnd, 0)
	}
}

func killExisting() {
	pid := os.Getpid()
	out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq bodami.exe", "/FO", "CSV", "/NH").Output()
	if err != nil {
		return
	}
	lines := strings.Split(string(out), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.Contains(line, "no tasks") {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 2 {
			continue
		}
		pidStr := strings.Trim(parts[1], "\" ")
		var otherPid int
		for _, c := range pidStr {
			if c >= '0' && c <= '9' {
				otherPid = otherPid*10 + int(c-'0')
			}
		}
		if otherPid > 0 && otherPid != pid {
			exec.Command("taskkill", "/F", "/PID", pidStr).Run()
		}
	}
}

func main() {
	hideConsole()

	logFile, err := os.OpenFile("bodami.log", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err == nil {
		log.SetOutput(io.MultiWriter(os.Stdout, logFile))
		defer logFile.Close()
	}

	user32 := syscall.NewLazyDLL("user32.dll")
	user32.NewProc("SetProcessDPIAware").Call()

	killExisting()

	signaling := NewSignalingClient(serverURL)
	quit := make(chan struct{})

	var peer *WebRTCPeer

	signaling.onMessage = func(msg SignalMessage) {
		switch msg.Type {
		case "session_created":
			log.Println("코드 생성:", msg.Code)

		case "helper_connected":
			log.Println("도우미 연결됨 → WebRTC 생성 시작")
			var err error
			peer, err = NewWebRTCPeer(signaling)
			if err != nil {
				log.Println("WebRTC 생성 실패:", err)
				return
			}
			log.Println("WebRTC 생성 완료 → Offer 생성")
			peer.CreateOffer()

		case "webrtc_answer":
			log.Println("Answer 수신")
			if peer != nil {
				peer.HandleAnswer(msg.SDP)
			}

		case "ice_candidate":
			if peer != nil && msg.Candidate != nil {
				peer.HandleCandidate(msg.Candidate)
			}

		case "session_end":
			log.Println("세션 종료 수신")
			if peer != nil {
				peer.Close()
				peer = nil
			}
			select {
			case <-quit:
			default:
				close(quit)
			}

		case "error":
			log.Println("오류:", msg.Message)
		}
	}

	err = signaling.Connect()
	if err != nil {
		log.Println("서버 연결 실패:", err)
		return
	}

	err = signaling.CreateSession()
	if err != nil {
		log.Println("세션 생성 실패:", err)
		return
	}

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	select {
	case <-sigChan:
	case <-quit:
	}

	if peer != nil {
		peer.Close()
	}
	signaling.Send(SignalMessage{Type: "session_end"})
	signaling.Close()
}
