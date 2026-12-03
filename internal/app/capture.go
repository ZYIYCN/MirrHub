package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mirrhub/mirrhub/internal/adb"
	"github.com/mirrhub/mirrhub/internal/video"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
)

const audioFrameFlag = uint32(1 << 30)
const audioErrorFlag = uint32(1 << 29)

const (
	videoQueueCapacity     = 3
	audioQueueCapacity     = 4
	requestKeyframeCommand = 8
	keyframeRequestGap     = 250 * time.Millisecond
)

type sharedVideoFrame struct {
	data       []byte
	pts        int64
	keyframe   bool
	generation uint64
	maxFPS     int
}

// captureSource owns the single Android helper for a device. Browser sessions
// keep independent WebRTC peers and tracks, but share this encoded frame source.
type captureSource struct {
	id      string
	serial  string
	display adb.DisplayInfo
	quality DeviceSettings
	ctx     context.Context
	cancel  context.CancelFunc

	mu        sync.RWMutex
	status    string
	message   string
	viewers   map[string]*session
	started   sync.Once
	close     sync.Once
	restart   atomic.Bool
	processMu sync.Mutex
	process   *os.Process

	controlMu     sync.Mutex
	controlWriter io.WriteCloser
	generation    atomic.Uint64
	keyframeMu    sync.Mutex
	keyframeAt    time.Time
	keyframeTimer *time.Timer
}

func newCaptureSource(id, serial string, display adb.DisplayInfo, quality DeviceSettings) *captureSource {
	ctx, cancel := context.WithCancel(context.Background())
	return &captureSource{
		id:      id,
		serial:  serial,
		display: display,
		quality: quality,
		ctx:     ctx,
		cancel:  cancel,
		status:  "connecting",
		viewers: make(map[string]*session),
	}
}

func (source *captureSource) addViewer(current *session) {
	source.mu.Lock()
	status, message := source.status, source.message
	source.viewers[current.id] = current
	source.mu.Unlock()
	current.mu.Lock()
	current.status = status
	current.message = message
	current.mu.Unlock()
}

func (source *captureSource) removeViewer(current *session) bool {
	source.mu.Lock()
	if source.viewers[current.id] == current {
		delete(source.viewers, current.id)
	}
	empty := len(source.viewers) == 0
	source.mu.Unlock()
	return empty
}

func (source *captureSource) viewersSnapshot() []*session {
	source.mu.RLock()
	viewers := make([]*session, 0, len(source.viewers))
	for _, current := range source.viewers {
		viewers = append(viewers, current)
	}
	source.mu.RUnlock()
	return viewers
}

func (source *captureSource) setStatus(status, message string) {
	source.mu.Lock()
	source.status = status
	source.message = message
	viewers := make([]*session, 0, len(source.viewers))
	for _, current := range source.viewers {
		viewers = append(viewers, current)
	}
	source.mu.Unlock()
	for _, current := range viewers {
		current.mu.Lock()
		current.status = status
		current.message = message
		current.mu.Unlock()
	}
}

func (source *captureSource) statusSnapshot() string {
	source.mu.RLock()
	defer source.mu.RUnlock()
	return source.status
}

func (source *captureSource) displaySnapshot() adb.DisplayInfo {
	source.mu.RLock()
	defer source.mu.RUnlock()
	return source.display
}

func (source *captureSource) setDisplay(display adb.DisplayInfo) {
	source.mu.Lock()
	source.display = display
	source.mu.Unlock()
}

func (source *captureSource) qualitySnapshot() DeviceSettings {
	source.mu.RLock()
	defer source.mu.RUnlock()
	return source.quality
}

func (source *captureSource) restartWith(quality DeviceSettings) {
	source.mu.Lock()
	source.quality = quality
	source.mu.Unlock()
	source.resetVideoPipelines()
	source.setStatus("reconnecting", "正在重建共享视频采集")
	source.restart.Store(true)
	source.processMu.Lock()
	if source.process != nil {
		_ = source.process.Kill()
	}
	source.processMu.Unlock()
}

func (source *captureSource) start(service *Service) {
	source.started.Do(func() { go service.streamSource(source) })
}

func (source *captureSource) stop() {
	source.close.Do(func() {
		source.keyframeMu.Lock()
		if source.keyframeTimer != nil {
			source.keyframeTimer.Stop()
			source.keyframeTimer = nil
		}
		source.keyframeMu.Unlock()
		source.cancel()
	})
}

func (source *captureSource) setControlWriter(writer io.WriteCloser) {
	source.controlMu.Lock()
	source.controlWriter = writer
	source.controlMu.Unlock()
	for _, current := range source.viewersSnapshot() {
		current.sendControlStatus("ready", "")
	}
}

func (source *captureSource) clearControlWriter(writer io.WriteCloser) {
	source.controlMu.Lock()
	if source.controlWriter == writer {
		source.controlWriter = nil
	}
	source.controlMu.Unlock()
}

func (source *captureSource) controlWriterReady() bool {
	source.controlMu.Lock()
	defer source.controlMu.Unlock()
	return source.controlWriter != nil
}

func (source *captureSource) writeControl(data []byte) error {
	source.controlMu.Lock()
	defer source.controlMu.Unlock()
	if source.controlWriter == nil {
		return fmt.Errorf("Android control channel is not ready")
	}
	_, err := source.controlWriter.Write(data)
	return err
}

func (source *captureSource) requestKeyframe() {
	if source.ctx.Err() != nil {
		return
	}
	source.keyframeMu.Lock()
	if source.keyframeTimer != nil {
		source.keyframeMu.Unlock()
		return
	}
	delay := keyframeRequestGap - time.Since(source.keyframeAt)
	if source.keyframeAt.IsZero() || delay <= 0 {
		source.keyframeAt = time.Now()
		source.keyframeMu.Unlock()
		source.sendKeyframeRequest()
		return
	}
	source.keyframeTimer = time.AfterFunc(delay, source.runScheduledKeyframeRequest)
	source.keyframeMu.Unlock()
}

func (source *captureSource) runScheduledKeyframeRequest() {
	source.keyframeMu.Lock()
	source.keyframeTimer = nil
	if source.ctx.Err() != nil {
		source.keyframeMu.Unlock()
		return
	}
	source.keyframeAt = time.Now()
	source.keyframeMu.Unlock()
	source.sendKeyframeRequest()
}

func (source *captureSource) sendKeyframeRequest() {
	if source.ctx.Err() != nil {
		return
	}
	if err := source.writeControl([]byte{controlCommand, requestKeyframeCommand}); err != nil {
		source.keyframeMu.Lock()
		source.keyframeAt = time.Time{}
		source.keyframeMu.Unlock()
	}
}

func (source *captureSource) sendControlResponse(flags uint32, data []byte) {
	for _, current := range source.viewersSnapshot() {
		current.sendControlResponse(flags, data)
	}
}

func (source *captureSource) broadcastAudioMode(enabled bool) {
	mode := "disabled"
	if enabled {
		mode = "enabled"
	}
	for _, current := range source.viewersSnapshot() {
		current.sendControlStatus("audio-mode", mode)
	}
}

func (source *captureSource) broadcastAudioError(message string) {
	for _, current := range source.viewersSnapshot() {
		current.sendControlStatus("audio-error", message)
	}
}

func (source *captureSource) resetVideoPipelines() {
	for _, current := range source.viewersSnapshot() {
		current.resetVideoPipeline()
	}
}

func (source *captureSource) broadcastVideo(frame *sharedVideoFrame) {
	needsKeyframe := false
	for _, current := range source.viewersSnapshot() {
		if current.enqueueVideo(frame) {
			needsKeyframe = true
		}
	}
	if needsKeyframe {
		source.requestKeyframe()
	}
}

func (source *captureSource) broadcastAudio(frame video.EncodedFrame) {
	message := make([]byte, 8+len(frame.Data))
	binary.BigEndian.PutUint64(message[:8], uint64(frame.PTS))
	copy(message[8:], frame.Data)
	for _, current := range source.viewersSnapshot() {
		current.enqueueAudio(message)
	}
}

func (current *session) activateVideoWriter(service *Service) {
	current.videoQueueMu.Lock()
	current.videoActive = true
	current.videoNeedsKeyframe = true
	drainVideoQueue(current.videoQueue)
	current.videoQueueMu.Unlock()
	current.videoWriterOnce.Do(func() { go current.runVideoWriter(service) })
}

func (current *session) resetVideoPipeline() {
	current.videoQueueMu.Lock()
	current.videoNeedsKeyframe = true
	drainVideoQueue(current.videoQueue)
	current.videoQueueMu.Unlock()
}

func drainVideoQueue(queue chan *sharedVideoFrame) {
	for {
		select {
		case <-queue:
		default:
			return
		}
	}
}

// enqueueVideo never waits for a network writer. On overflow it discards the
// pending GOP for this viewer and resumes only from a new keyframe.
func (current *session) enqueueVideo(frame *sharedVideoFrame) bool {
	if current.ctx.Err() != nil {
		return false
	}
	current.videoQueueMu.Lock()
	defer current.videoQueueMu.Unlock()
	if !current.videoActive || current.videoNeedsKeyframe && !frame.keyframe {
		return false
	}
	select {
	case current.videoQueue <- frame:
		if frame.keyframe {
			current.videoNeedsKeyframe = false
		}
		return false
	default:
		drainVideoQueue(current.videoQueue)
		current.videoNeedsKeyframe = true
		if frame.keyframe {
			current.videoQueue <- frame
			current.videoNeedsKeyframe = false
			return false
		}
		return true
	}
}

func (current *session) runVideoWriter(service *Service) {
	packetizer := rtp.NewPacketizer(1200, 0, 0, &codecs.H264Payloader{}, rtp.NewRandomSequencer(), 90000)
	var previousPTS int64
	var generation uint64
	for {
		select {
		case <-current.ctx.Done():
			return
		case frame := <-current.videoQueue:
			if frame == nil {
				continue
			}
			if generation != 0 && generation != frame.generation {
				packetizer.SkipSamples(fallbackFrameTicks(frame.maxFPS))
				previousPTS = 0
			}
			generation = frame.generation
			if previousPTS > 0 {
				deltaUS := int64(0)
				if frame.pts > previousPTS {
					deltaUS = frame.pts - previousPTS
				}
				packetizer.SkipSamples(ptsDeltaTicks(deltaUS, frame.maxFPS))
			}
			previousPTS = frame.pts
			for _, packet := range packetizer.Packetize(frame.data, 0) {
				if err := current.track.WriteRTP(packet); err != nil {
					if current.ctx.Err() == nil && service.cfg.Logger != nil {
						service.cfg.Logger.Printf("session %s for device %s video writer failed: %v", current.id, current.serial, err)
					}
					service.closeSession(current)
					return
				}
			}
		}
	}
}

func (current *session) readRTCP() {
	for current.ctx.Err() == nil {
		packets, _, err := current.rtpSender.ReadRTCP()
		if err != nil {
			return
		}
		for _, packet := range packets {
			switch packet.(type) {
			case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
				if current.source != nil {
					current.source.requestKeyframe()
				}
			}
		}
	}
}

func (current *session) startAudioWriter() {
	current.audioWriterOnce.Do(func() { go current.runAudioWriter() })
}

func (current *session) enqueueAudio(message []byte) {
	if current.ctx.Err() != nil {
		return
	}
	select {
	case current.audioQueue <- message:
	default:
		for {
			select {
			case <-current.audioQueue:
			default:
				select {
				case current.audioQueue <- message:
				default:
				}
				return
			}
		}
	}
}

func (current *session) runAudioWriter() {
	for {
		select {
		case <-current.ctx.Done():
			return
		case message := <-current.audioQueue:
			current.mu.RLock()
			channel := current.audioData
			current.mu.RUnlock()
			if channel == nil || channel.ReadyState() != webrtc.DataChannelStateOpen || channel.BufferedAmount() >= 16*1024 {
				continue
			}
			_ = channel.Send(message)
		}
	}
}

func (s *Service) streamSource(source *captureSource) {
	for source.ctx.Err() == nil {
		source.restart.Store(false)
		quality := source.qualitySnapshot()
		generation := source.generation.Add(1)
		source.resetVideoPipelines()
		if s.cfg.Logger != nil {
			s.cfg.Logger.Printf("capture %s for device %s starting MirrHub Android capture helper (max-size=%d, bitrate=%d, max-fps=%d)", source.id, source.serial, quality.MaxSize, quality.Bitrate, quality.MaxFPS)
		}
		cmd, cleanupCapture, err := s.cfg.ADB.StartCapture(source.ctx, source.serial, source.id, source.displaySnapshot(), quality.MaxSize, quality.Bitrate, quality.MaxFPS, quality.AudioEnabled)
		if err != nil {
			s.failCapture(source, err)
			return
		}
		cleanupDone := false
		cleanup := func() {
			if !cleanupDone {
				cleanupCapture()
				cleanupDone = true
			}
		}
		var captureStderr bytes.Buffer
		cmd.Stderr = &captureStderr
		stdin, err := cmd.StdinPipe()
		if err != nil {
			cleanup()
			s.failCapture(source, fmt.Errorf("could not open Android capture helper control pipe: %w", err))
			return
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			_ = stdin.Close()
			cleanup()
			s.failCapture(source, err)
			return
		}
		source.processMu.Lock()
		err = cmd.Start()
		if err == nil {
			source.process = cmd.Process
			if source.restart.Load() {
				_ = source.process.Kill()
			}
		}
		source.processMu.Unlock()
		if err != nil {
			_ = stdin.Close()
			cleanup()
			s.failCapture(source, fmt.Errorf("could not start Android capture helper: %w", err))
			return
		}
		var orientationRestart atomic.Bool
		source.setControlWriter(stdin)
		source.broadcastAudioMode(quality.AudioEnabled)
		s.attachAISessionToCapture(source)
		streamErr := video.ReadEncodedFrames(stdout, func(frame video.EncodedFrame) error {
			if source.ctx.Err() != nil {
				return source.ctx.Err()
			}
			if frame.CodecFlags&controlResponseFlag != 0 {
				if frame.CodecFlags&^controlResponseFlag == controlResponseDisplayChanged {
					orientationRestart.Store(true)
					source.resetVideoPipelines()
					source.setStatus("reconnecting", "检测到手机屏幕方向变化，正在调整实时画面")
					if cmd.Process != nil {
						_ = cmd.Process.Kill()
					}
					return nil
				}
				s.recordAIControlResponse(source.serial, frame.CodecFlags, frame.Data)
				source.sendControlResponse(frame.CodecFlags, frame.Data)
				return nil
			}
			if frame.CodecFlags&audioFrameFlag != 0 {
				source.broadcastAudio(frame)
				return nil
			}
			if frame.CodecFlags&audioErrorFlag != 0 {
				message := strings.TrimSpace(string(frame.Data))
				source.broadcastAudioError(message)
				if s.cfg.Logger != nil {
					s.cfg.Logger.Printf("capture %s for device %s audio unavailable: %s", source.id, source.serial, message)
				}
				return nil
			}
			source.broadcastVideo(&sharedVideoFrame{
				data: frame.Data, pts: frame.PTS, keyframe: frame.CodecFlags&1 != 0,
				generation: generation, maxFPS: quality.MaxFPS,
			})
			if source.statusSnapshot() != "streaming" {
				source.setStatus("streaming", "")
				if s.cfg.Logger != nil {
					s.cfg.Logger.Printf("capture %s for device %s received first video frame", source.id, source.serial)
				}
			}
			return nil
		})
		if streamErr != nil {
			_ = stdin.Close()
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		}
		waitErr := cmd.Wait()
		source.processMu.Lock()
		if source.process == cmd.Process {
			source.process = nil
		}
		source.processMu.Unlock()
		source.clearControlWriter(stdin)
		_ = stdin.Close()
		cleanup()
		if s.cfg.Logger != nil && captureStderr.Len() > 0 {
			s.cfg.Logger.Printf("capture %s Android capture helper diagnostics:\n%s", source.id, strings.TrimSpace(captureStderr.String()))
		}
		if source.ctx.Err() != nil {
			return
		}
		if orientationRestart.Load() {
			display, displayErr := s.captureDisplay(source.ctx, source.serial, true)
			if displayErr != nil {
				s.failCapture(source, fmt.Errorf("could not refresh Android display configuration after rotation: %w", displayErr))
				return
			}
			source.setDisplay(display)
			continue
		}
		if source.restart.Swap(false) {
			continue
		}
		if streamErr != nil && !errors.Is(streamErr, context.Canceled) {
			if details := strings.TrimSpace(captureStderr.String()); details != "" {
				streamErr = fmt.Errorf("%w; Android capture helper stderr: %s", streamErr, details)
			}
			s.failCapture(source, fmt.Errorf("could not read Android H.264 stream: %w", streamErr))
			return
		}
		if source.statusSnapshot() != "streaming" {
			if waitErr == nil {
				waitErr = errors.New("Android capture helper exited before producing a video frame")
			} else {
				waitErr = fmt.Errorf("Android capture helper exited before producing a video frame: %w", waitErr)
			}
			if details := strings.TrimSpace(captureStderr.String()); details != "" {
				waitErr = fmt.Errorf("%w; capture helper stderr: %s", waitErr, details)
			}
			s.failCapture(source, fmt.Errorf("Android capture helper failed: %w", waitErr))
			return
		}
		select {
		case <-source.ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (s *Service) failCapture(source *captureSource, err error) {
	source.setStatus("error", err.Error())
	if s.cfg.Logger != nil {
		s.cfg.Logger.Printf("capture %s for device %s failed: %v", source.id, source.serial, err)
	}
	source.stop()
	s.mu.Lock()
	if s.captures[source.serial] == source {
		delete(s.captures, source.serial)
	}
	s.mu.Unlock()
	for _, current := range source.viewersSnapshot() {
		_ = current.peer.Close()
	}
}
