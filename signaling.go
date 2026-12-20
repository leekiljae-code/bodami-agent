package main

import (
	"encoding/json"
	"fmt"
	"log"
	"sync"

	"github.com/gorilla/websocket"
)

type SignalMessage struct {
	Type      string          `json:"type"`
	Code      string          `json:"code,omitempty"`
	SDP       json.RawMessage `json:"sdp,omitempty"`
	Candidate json.RawMessage `json:"candidate,omitempty"`
	Message   string          `json:"message,omitempty"`
}

type SignalingClient struct {
	conn     *websocket.Conn
	serverURL string
	onMessage func(SignalMessage)
	mu        sync.Mutex
}

func NewSignalingClient(serverURL string) *SignalingClient {
	return &SignalingClient{
		serverURL: serverURL,
	}
}

func (s *SignalingClient) Connect() error {
	conn, _, err := websocket.DefaultDialer.Dial(s.serverURL, nil)
	if err != nil {
		return fmt.Errorf("서버 연결 실패: %w", err)
	}
	s.conn = conn
	log.Println("서버 연결 성공")

	go s.readMessages()
	return nil
}

func (s *SignalingClient) readMessages() {
	for {
		_, msg, err := s.conn.ReadMessage()
		if err != nil {
			log.Println("메시지 수신 오류:", err)
			return
		}

		var signal SignalMessage
		if err := json.Unmarshal(msg, &signal); err != nil {
			continue
		}

		if s.onMessage != nil {
			s.onMessage(signal)
		}
	}
}

func (s *SignalingClient) Send(msg SignalMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return s.conn.WriteMessage(websocket.TextMessage, data)
}

func (s *SignalingClient) CreateSession() error {
	return s.Send(SignalMessage{Type: "create_session"})
}

func (s *SignalingClient) Close() {
	if s.conn != nil {
		s.conn.Close()
	}
}