package main

import (
	"encoding/json"
	"image"
	"log"
	"sync"
	"time"

	"github.com/kbinani/screenshot"
	"github.com/pion/mediadevices/pkg/codec"
	"github.com/pion/mediadevices/pkg/codec/vpx"
	mVideo "github.com/pion/mediadevices/pkg/io/video"
	"github.com/pion/mediadevices/pkg/prop"
	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v3"
	"github.com/pion/webrtc/v3/pkg/media"
	"golang.org/x/image/draw"
)

type WebRTCPeer struct {
	pc         *webrtc.PeerConnection
	videoTrack *webrtc.TrackLocalStaticSample
	controlDC  *webrtc.DataChannel
	signaling  *SignalingClient
	stop       chan struct{}
	keyFrame   chan struct{}
}

const captureWidth = 1920
const targetFPS = 15

type screenReader struct {
	mu    sync.Mutex
	frame *image.RGBA
}

func (s *screenReader) Read() (image.Image, func(), error) {
	s.mu.Lock()
	f := s.frame
	s.mu.Unlock()
	if f == nil {
		f = image.NewRGBA(image.Rect(0, 0, captureWidth, captureWidth*9/16))
	}
	return f, func() {}, nil
}

func NewWebRTCPeer(signaling *SignalingClient) (*WebRTCPeer, error) {
	config := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{
			{URLs: []string{"stun:stun.l.google.com:19302"}},
			{URLs: []string{"stun:stun1.l.google.com:19302"}},
		},
	}

	pc, err := webrtc.NewPeerConnection(config)
	if err != nil {
		return nil, err
	}

	peer := &WebRTCPeer{
		pc:        pc,
		signaling: signaling,
		stop:      make(chan struct{}),
		keyFrame:  make(chan struct{}, 1),
	}

	videoTrack, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8},
		"video",
		"bodami-screen",
	)
	if err != nil {
		return nil, err
	}
	peer.videoTrack = videoTrack

	rtpSender, err := pc.AddTrack(videoTrack)
	if err != nil {
		return nil, err
	}

	go func() {
		for {
			pkts, _, rtcpErr := rtpSender.ReadRTCP()
			if rtcpErr != nil {
				return
			}
			for _, pkt := range pkts {
				switch pkt.(type) {
				case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
					select {
					case peer.keyFrame <- struct{}{}:
					default:
					}
				}
			}
		}
	}()

	controlDC, err := pc.CreateDataChannel("control", nil)
	if err != nil {
		return nil, err
	}
	peer.controlDC = controlDC

	controlDC.OnMessage(func(msg webrtc.DataChannelMessage) {
		HandleInput(msg.Data)
	})

	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		candidateJSON, err := json.Marshal(c.ToJSON())
		if err != nil {
			return
		}
		signaling.Send(SignalMessage{
			Type:      "ice_candidate",
			Candidate: candidateJSON,
		})
	})

	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		log.Println("연결 상태:", s.String())
		if s == webrtc.PeerConnectionStateConnected {
			log.Println("화면 전송 시작")
			go peer.captureAndSend()
		}
		if s == webrtc.PeerConnectionStateFailed || s == webrtc.PeerConnectionStateClosed {
			peer.closeOnce()
		}
	})

	return peer, nil
}

func (p *WebRTCPeer) CreateOffer() error {
	offer, err := p.pc.CreateOffer(nil)
	if err != nil {
		return err
	}

	err = p.pc.SetLocalDescription(offer)
	if err != nil {
		return err
	}

	sdpJSON, err := json.Marshal(p.pc.LocalDescription())
	if err != nil {
		return err
	}

	return p.signaling.Send(SignalMessage{
		Type: "webrtc_offer",
		SDP:  sdpJSON,
	})
}

func (p *WebRTCPeer) HandleAnswer(sdpData json.RawMessage) error {
	var sd webrtc.SessionDescription
	if err := json.Unmarshal(sdpData, &sd); err != nil {
		return err
	}
	return p.pc.SetRemoteDescription(sd)
}

func (p *WebRTCPeer) HandleCandidate(candidateData json.RawMessage) error {
	var candidate webrtc.ICECandidateInit
	if err := json.Unmarshal(candidateData, &candidate); err != nil {
		return err
	}
	return p.pc.AddICECandidate(candidate)
}

func resizeImage(src image.Image, maxWidth int) *image.RGBA {
	bounds := src.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()

	if w <= maxWidth {
		rgba := image.NewRGBA(bounds)
		draw.Copy(rgba, image.Point{}, src, bounds, draw.Src, nil)
		return rgba
	}

	newW := maxWidth
	newH := h * maxWidth / w

	dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, bounds, draw.Src, nil)
	return dst
}

func (p *WebRTCPeer) captureAndSend() {
	displayBounds := screenshot.GetDisplayBounds(0)

	testImg, err := screenshot.CaptureRect(displayBounds)
	if err != nil {
		log.Println("화면 캡처 실패:", err)
		return
	}
	resized := resizeImage(testImg, captureWidth)
	frameW := resized.Bounds().Dx()
	frameH := resized.Bounds().Dy()

	SetScreenScale(displayBounds.Dx(), displayBounds.Dy(), frameW, frameH)

	sr := &screenReader{
		frame: resized,
	}

	reader := mVideo.ReaderFunc(func() (image.Image, func(), error) {
		return sr.Read()
	})

	vp8Params, err := vpx.NewVP8Params()
	if err != nil {
		log.Println("VP8 파라미터 생성 실패:", err)
		return
	}
	vp8Params.BitRate = 3_000_000
	vp8Params.KeyFrameInterval = 150
	vp8Params.RateControlEndUsage = vpx.RateControlCBR

	mediaProp := prop.Media{
		Video: prop.Video{
			Width:     frameW,
			Height:    frameH,
			FrameRate: float32(targetFPS),
		},
	}

	encoder, err := vp8Params.BuildVideoEncoder(reader, mediaProp)
	if err != nil {
		log.Println("VP8 인코더 생성 실패:", err)
		return
	}
	defer encoder.Close()

	log.Printf("VP8 MediaStream 시작: %dx%d → %dx%d, %dFPS",
		displayBounds.Dx(), displayBounds.Dy(), frameW, frameH, targetFPS)

	ticker := time.NewTicker(time.Second / time.Duration(targetFPS))
	defer ticker.Stop()

	frameCount := 0
	lastSent := time.Now()

	for {
		select {
		case <-p.stop:
			return
		case <-p.keyFrame:
			if kf, ok := encoder.(codec.KeyFrameController); ok {
				kf.ForceKeyFrame()
			}
		case <-ticker.C:
			img, captureErr := screenshot.CaptureRect(displayBounds)
			if captureErr != nil {
				continue
			}

			newFrame := resizeImage(img, captureWidth)
			sr.mu.Lock()
			sr.frame = newFrame
			sr.mu.Unlock()

			encoded, release, readErr := encoder.Read()
			if readErr != nil {
				continue
			}

			data := make([]byte, len(encoded))
			copy(data, encoded)
			if release != nil {
				release()
			}

			now := time.Now()
			writeErr := p.videoTrack.WriteSample(media.Sample{
				Data:     data,
				Duration: now.Sub(lastSent),
			})
			lastSent = now
			if writeErr != nil {
				log.Println("프레임 전송 실패:", writeErr)
				continue
			}

			frameCount++
			if frameCount%targetFPS == 0 {
				log.Printf("전송 중: %d프레임, %d bytes", frameCount, len(data))
			}
		}
	}
}

func (p *WebRTCPeer) closeOnce() {
	select {
	case <-p.stop:
	default:
		close(p.stop)
	}
}

func (p *WebRTCPeer) Close() {
	p.closeOnce()
	if p.pc != nil {
		p.pc.Close()
	}
}
