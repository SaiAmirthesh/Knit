package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"Knit/internal/protocol"
	"Knit/internal/role"
	"Knit/internal/storage"
	"Knit/internal/transfer"
)

type outgoingTransfer struct {
	offer      transfer.FileOffer
	file       *os.File
	cancel     context.CancelFunc
	streamDone chan struct{}
	streaming  bool
	startTime  time.Time
	acked      uint64
	lastEmit   time.Time
	bytesSent  uint64
}

type incomingTransfer struct {
	mu        sync.Mutex
	meta      storage.Meta
	staging   *storage.Staging
	startTime time.Time
	lastEmit  time.Time
	bytesRecv uint64
}

// enqueueData queues bulk transfer frames (CHUNK_DATA and trailing TRANSFER_COMMIT)
// on dataCh in strict FIFO order so TRANSFER_COMMIT can never jump ahead of the last chunk.
func (s *PeerSession) enqueueData(ctx context.Context, f protocol.Frame) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.done:
		return ErrSessionClosed
	case s.dataCh <- f:
		return nil
	}
}

func (s *PeerSession) cleanupTransfersOnClose() {
	s.xferMu.Lock()
	out := s.outXfer
	in := s.inXfer
	s.outXfer = nil
	s.inXfer = nil
	s.pendingOffer = nil
	s.transferActive.Store(false)
	s.xferMu.Unlock()

	if out != nil {
		if out.cancel != nil {
			out.cancel()
		}
		if out.streaming {
			<-out.streamDone
		}
		if out.file != nil {
			_ = out.file.Close()
		}
	}
	if in != nil && in.staging != nil {
		// Preserve partial data on unexpected disconnect so resume works.
		in.mu.Lock()
		_ = in.staging.Pause()
		in.mu.Unlock()
	}
}

// SendFile opens path, computes upfront metadata and total chunk count, and sends TRANSFER_INIT.
func (s *PeerSession) SendFile(path string) (string, error) {
	if !s.roleMgr.CanSend() {
		return "", ErrRoleViolation
	}

	s.xferMu.Lock()
	busy := s.outXfer != nil || s.inXfer != nil || s.pendingOffer != nil
	s.xferMu.Unlock()
	if busy {
		return "", ErrTransferBusy
	}

	offer, err := transfer.PrepareFile(path, s.cfg.ChunkSize)
	if err != nil {
		return "", err
	}

	f, err := os.Open(path)
	if err != nil {
		return "", err
	}

	initFrame, err := protocol.NewJSONFrame(protocol.MsgTransferInit, offer.ToInitPayload())
	if err != nil {
		_ = f.Close()
		return "", err
	}

	s.xferMu.Lock()
	if s.outXfer != nil || s.inXfer != nil || s.pendingOffer != nil {
		s.xferMu.Unlock()
		_ = f.Close()
		return "", ErrTransferBusy
	}
	s.outXfer = &outgoingTransfer{
		offer:      offer,
		file:       f,
		streamDone: make(chan struct{}),
		startTime:  time.Now(),
	}
	s.transferActive.Store(true)
	s.xferMu.Unlock()

	if err := s.enqueueCtrl(initFrame); err != nil {
		s.xferMu.Lock()
		if s.outXfer != nil && s.outXfer.offer.TransferID == offer.TransferID {
			s.outXfer = nil
			s.transferActive.Store(false)
		}
		s.xferMu.Unlock()
		_ = f.Close()
		return "", err
	}

	emit(s.events, Event{
		Type:        EventTransferOffered,
		PeerName:    s.peerName,
		TransferID:  offer.TransferID,
		FileName:    offer.FileName,
		Kind:        string(offer.Kind),
		TotalSize:   offer.TotalSize,
		TotalChunks: offer.TotalChunks,
	})
	return offer.TransferID, nil
}

// AcceptTransfer accepts the pending incoming transfer and begins receiving into Downloads/Knit.
func (s *PeerSession) AcceptTransfer() error {
	s.xferMu.Lock()
	offer := s.pendingOffer
	if offer == nil || s.inXfer != nil {
		s.xferMu.Unlock()
		return ErrNoTransfer
	}
	s.pendingOffer = nil
	s.xferMu.Unlock()

	destDir := s.cfg.DestDir
	if destDir == "" {
		var err error
		destDir, err = storage.DefaultDestDir()
		if err != nil {
			s.rejectOffer(offer.TransferID, "storage_error")
			return err
		}
	}

	meta := storage.Meta{
		TransferID:  offer.TransferID,
		Kind:        offer.Kind,
		FileName:    offer.FileName,
		MimeType:    offer.MimeType,
		TotalSize:   offer.TotalSize,
		ChunkSize:   offer.ChunkSize,
		TotalChunks: offer.TotalChunks,
		FileSHA256:  offer.FileSHA256,
	}

	st, resumed, err := storage.OpenStaging(destDir, meta)
	if err != nil {
		s.rejectOffer(offer.TransferID, "storage_error")
		return err
	}

	s.xferMu.Lock()
	s.inXfer = &incomingTransfer{
		meta:      st.Meta(),
		staging:   st,
		startTime: time.Now(),
	}
	s.transferActive.Store(true)
	s.xferMu.Unlock()

	accFrame, err := protocol.NewJSONFrame(protocol.MsgTransferAccept, protocol.TransferAcceptPayload{
		TransferID:        offer.TransferID,
		Resume:            resumed,
		ReceivedBitmapB64: st.Bitmap().EncodeBase64(),
	})
	if err != nil {
		s.xferMu.Lock()
		s.inXfer = nil
		s.transferActive.Store(false)
		s.xferMu.Unlock()
		_ = st.Pause()
		return err
	}
	return s.enqueueCtrl(accFrame)
}

// RejectTransfer declines the pending incoming transfer offer.
func (s *PeerSession) RejectTransfer(reason string) error {
	s.xferMu.Lock()
	offer := s.pendingOffer
	s.pendingOffer = nil
	s.xferMu.Unlock()
	if offer == nil {
		return ErrNoTransfer
	}
	if reason == "" {
		reason = "user_declined"
	}
	return s.rejectOffer(offer.TransferID, reason)
}

func (s *PeerSession) rejectOffer(transferID, reason string) error {
	f, err := protocol.NewJSONFrame(protocol.MsgTransferReject, protocol.TransferRejectPayload{
		TransferID: transferID,
		Reason:     reason,
	})
	if err != nil {
		return err
	}
	return s.enqueueCtrl(f)
}

// PauseTransfer pauses the active transfer while keeping .knitpart/.knitmeta for resume.
func (s *PeerSession) PauseTransfer() error {
	return s.abortOrPause(false, "user_paused")
}

// AbortTransfer aborts and rolls back the active transfer, deleting .knitpart and .knitmeta.
func (s *PeerSession) AbortTransfer() error {
	return s.abortOrPause(true, "user_aborted")
}

func (s *PeerSession) abortOrPause(rollback bool, reason string) error {
	s.xferMu.Lock()
	var transferID string
	out := s.outXfer
	in := s.inXfer
	pending := s.pendingOffer

	switch {
	case out != nil:
		transferID = out.offer.TransferID
		s.outXfer = nil
		s.transferActive.Store(false)
	case in != nil:
		transferID = in.meta.TransferID
		s.inXfer = nil
		s.transferActive.Store(false)
	case pending != nil:
		transferID = pending.TransferID
		s.pendingOffer = nil
	default:
		s.xferMu.Unlock()
		return ErrNoTransfer
	}
	s.xferMu.Unlock()

	if out != nil {
		if out.cancel != nil {
			out.cancel()
		}
		if out.streaming {
			<-out.streamDone
		}
		if out.file != nil {
			_ = out.file.Close()
		}
	}
	if in != nil && in.staging != nil {
		in.mu.Lock()
		if rollback {
			_ = in.staging.Rollback()
		} else {
			_ = in.staging.Pause()
		}
		in.mu.Unlock()
	}

	f, err := protocol.NewJSONFrame(protocol.MsgTransferAbort, protocol.TransferAbortPayload{
		TransferID: transferID,
		Rollback:   rollback,
		Reason:     reason,
	})
	if err != nil {
		return err
	}
	emit(s.events, Event{
		Type:       EventTransferAborted,
		PeerName:   s.peerName,
		TransferID: transferID,
		Rollback:   rollback,
		Reason:     reason,
	})
	return s.enqueueCtrl(f)
}

func (s *PeerSession) handleTransferInit(f protocol.Frame) {
	if s.roleMgr.Current() == role.Sender {
		s.sendError(protocol.ErrCodeRoleViolation, "only the current SENDER may send TRANSFER_INIT")
		return
	}
	var offer protocol.TransferInitPayload
	if err := protocol.DecodeJSON(f, &offer); err != nil {
		s.sendError(protocol.ErrCodeBadFrame, "invalid TRANSFER_INIT payload")
		return
	}

	if _, err := protocol.ParseUUID16(offer.TransferID); err != nil {
		_ = s.rejectOffer(offer.TransferID, "invalid_id")
		return
	}
	safeName, err := storage.SanitizeFilename(offer.FileName)
	if err != nil {
		_ = s.rejectOffer(offer.TransferID, "invalid_name")
		return
	}
	offer.FileName = safeName

	if offer.ChunkSize == 0 || uint64(offer.ChunkSize)+protocol.ChunkHeaderSize > protocol.MaxDataPayload {
		_ = s.rejectOffer(offer.TransferID, "invalid_chunk_size")
		return
	}

	// Verify total_chunks matches total_size and chunk_size.
	var expectedChunks uint64
	if offer.TotalSize > 0 {
		cs := uint64(offer.ChunkSize)
		expectedChunks = (offer.TotalSize + cs - 1) / cs
	}
	if offer.TotalChunks != expectedChunks {
		_ = s.rejectOffer(offer.TransferID, "invalid_chunk_count")
		return
	}

	s.xferMu.Lock()
	busy := s.pendingOffer != nil || s.inXfer != nil || s.outXfer != nil
	s.xferMu.Unlock()
	if busy {
		_ = s.rejectOffer(offer.TransferID, "busy")
		return
	}

	destDir := s.cfg.DestDir
	if destDir == "" {
		destDir, err = storage.DefaultDestDir()
		if err != nil {
			_ = s.rejectOffer(offer.TransferID, "storage_error")
			return
		}
	}

	// Check if a matching partial staging session already exists for resume.
	var resumed bool
	var alreadyDone uint64
	remainingBytes := offer.TotalSize
	if existing, found, err := storage.LoadMeta(destDir, offer.TransferID); err == nil && found {
		if existing.TransferID == offer.TransferID && existing.FileSHA256 == offer.FileSHA256 &&
			existing.TotalSize == offer.TotalSize && existing.ChunkSize == offer.ChunkSize &&
			existing.TotalChunks == offer.TotalChunks {
			if bm, bErr := storage.DecodeBitmapBase64(existing.ReceivedBitmapB64, offer.TotalChunks); bErr == nil {
				resumed = true
				alreadyDone = bm.Count()
				haveBytes := alreadyDone * uint64(offer.ChunkSize)
				if haveBytes >= offer.TotalSize {
					remainingBytes = 0
				} else {
					remainingBytes = offer.TotalSize - haveBytes
				}
			}
		}
	}

	// Check free disk space on platforms that support it.
	if avail, err := storage.AvailableSpace(destDir); err == nil && avail < remainingBytes {
		_ = s.rejectOffer(offer.TransferID, "insufficient_space")
		emit(s.events, Event{
			Type:       EventTransferRejected,
			PeerName:   s.peerName,
			TransferID: offer.TransferID,
			FileName:   offer.FileName,
			Reason:     "insufficient_space",
		})
		return
	}

	s.xferMu.Lock()
	s.pendingOffer = &offer
	s.xferMu.Unlock()

	emit(s.events, Event{
		Type:        EventTransferOffer,
		PeerName:    s.peerName,
		TransferID:  offer.TransferID,
		FileName:    offer.FileName,
		Kind:        offer.Kind,
		TotalSize:   offer.TotalSize,
		TotalChunks: offer.TotalChunks,
		ChunksDone:  alreadyDone,
		Resume:      resumed,
	})

	if s.cfg.AutoAccept {
		if err := s.AcceptTransfer(); err != nil {
			emit(s.events, Event{Type: EventError, Err: err, Reason: err.Error()})
		}
	}
}

func (s *PeerSession) handleTransferAccept(f protocol.Frame) {
	var acc protocol.TransferAcceptPayload
	if err := protocol.DecodeJSON(f, &acc); err != nil {
		s.sendError(protocol.ErrCodeBadFrame, "invalid TRANSFER_ACCEPT payload")
		return
	}

	s.xferMu.Lock()
	out := s.outXfer
	if out == nil || out.offer.TransferID != acc.TransferID || out.streaming {
		s.xferMu.Unlock()
		return
	}
	bm, err := storage.DecodeBitmapBase64(acc.ReceivedBitmapB64, out.offer.TotalChunks)
	if err != nil {
		s.xferMu.Unlock()
		s.sendError(protocol.ErrCodeBadFrame, "invalid resume bitmap")
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	out.cancel = cancel
	out.streaming = true
	out.acked = bm.Count()
	out.startTime = time.Now()
	s.xferMu.Unlock()

	go s.streamChunks(ctx, out, bm)
}

func (s *PeerSession) streamChunks(ctx context.Context, out *outgoingTransfer, skip *storage.Bitmap) {
	defer close(out.streamDone)

	offer := out.offer
	for idx := uint64(0); idx < offer.TotalChunks; idx++ {
		if skip.Has(idx) {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-s.done:
			return
		default:
		}

		data, err := transfer.ReadChunk(out.file, offer.ChunkSize, offer.TotalSize, idx)
		if err != nil {
			emit(s.events, Event{Type: EventError, Err: err, Reason: fmt.Sprintf("read chunk %d failed", idx)})
			_ = s.abortOrPause(false, "read_error")
			return
		}
		payload, err := protocol.EncodeChunkPayload(offer.TransferUID, idx, data)
		if err != nil {
			emit(s.events, Event{Type: EventError, Err: err})
			return
		}
		frame := protocol.Frame{
			Version: protocol.Version,
			Type:    protocol.MsgChunkData,
			Payload: payload,
		}
		if err := s.enqueueData(ctx, frame); err != nil {
			return
		}
	}

	// Send TRANSFER_COMMIT on dataCh so it strictly follows the final CHUNK_DATA frame.
	commitFrame, err := protocol.NewJSONFrame(protocol.MsgTransferCommit, protocol.TransferCommitPayload{
		TransferID: offer.TransferID,
	})
	if err != nil {
		return
	}
	_ = s.enqueueData(ctx, commitFrame)
}

func (s *PeerSession) handleTransferReject(f protocol.Frame) {
	var rej protocol.TransferRejectPayload
	if err := protocol.DecodeJSON(f, &rej); err != nil {
		return
	}

	s.xferMu.Lock()
	out := s.outXfer
	if out == nil || out.offer.TransferID != rej.TransferID {
		s.xferMu.Unlock()
		return
	}
	s.outXfer = nil
	s.transferActive.Store(false)
	s.xferMu.Unlock()

	if out.file != nil {
		_ = out.file.Close()
	}
	emit(s.events, Event{
		Type:       EventTransferRejected,
		PeerName:   s.peerName,
		TransferID: rej.TransferID,
		FileName:   out.offer.FileName,
		Reason:     rej.Reason,
	})
}

func (s *PeerSession) handleChunkData(f protocol.Frame) {
	chunk, err := protocol.DecodeChunkPayload(f.Payload)
	if err != nil {
		if errors.Is(err, protocol.ErrChunkCRCMismatch) {
			s.sendError(protocol.ErrCodeChecksumMismatch, err.Error())
		} else {
			s.sendError(protocol.ErrCodeBadFrame, err.Error())
		}
		return
	}
	tid := protocol.FormatUUID16(chunk.TransferID)

	s.xferMu.Lock()
	in := s.inXfer
	s.xferMu.Unlock()
	if in == nil || in.meta.TransferID != tid {
		return
	}

	in.mu.Lock()
	if err := in.staging.WriteChunk(chunk.Index, chunk.Data); err != nil {
		in.mu.Unlock()
		s.sendError(protocol.ErrCodeBadFrame, err.Error())
		emit(s.events, Event{Type: EventError, Err: err, Reason: err.Error()})
		return
	}
	// Persist metadata before sending CHUNK_ACK so every ACKed chunk is durable for resume.
	if err := in.staging.FlushMeta(); err != nil {
		in.mu.Unlock()
		emit(s.events, Event{Type: EventError, Err: err, Reason: "failed to flush staging metadata"})
		return
	}
	contiguous := in.staging.Bitmap().Contiguous()
	done := in.staging.Bitmap().Count()
	in.bytesRecv += uint64(len(chunk.Data))
	bytesRecv := in.bytesRecv
	now := time.Now()
	emitNow := shouldEmitProgress(done, in.meta.TotalChunks, in.lastEmit, now)
	if emitNow {
		in.lastEmit = now
	}
	in.mu.Unlock()

	ackFrame, err := protocol.NewJSONFrame(protocol.MsgChunkAck, protocol.ChunkAckPayload{
		TransferID: tid,
		ChunkIndex: chunk.Index,
		Contiguous: contiguous,
	})
	if err == nil {
		_ = s.enqueueCtrl(ackFrame)
	}

	if emitNow {
		elapsed := now.Sub(in.startTime).Seconds()
		var bps float64
		if elapsed > 0 {
			bps = float64(bytesRecv) / elapsed
		}
		emit(s.events, Event{
			Type:        EventTransferProgress,
			PeerName:    s.peerName,
			TransferID:  tid,
			FileName:    in.meta.FileName,
			TotalSize:   in.meta.TotalSize,
			TotalChunks: in.meta.TotalChunks,
			ChunksDone:  done,
			BytesPerSec: bps,
		})
	}
}

func (s *PeerSession) handleChunkAck(f protocol.Frame) {
	var ack protocol.ChunkAckPayload
	if err := protocol.DecodeJSON(f, &ack); err != nil {
		return
	}

	s.xferMu.Lock()
	out := s.outXfer
	if out == nil || out.offer.TransferID != ack.TransferID {
		s.xferMu.Unlock()
		return
	}
	out.acked++
	chunkBytes := uint64(out.offer.ChunkSize)
	if ack.ChunkIndex == out.offer.TotalChunks-1 && out.offer.TotalSize%uint64(out.offer.ChunkSize) != 0 {
		chunkBytes = out.offer.TotalSize % uint64(out.offer.ChunkSize)
	}
	out.bytesSent += chunkBytes
	done := out.acked
	total := out.offer.TotalChunks
	now := time.Now()
	emitNow := shouldEmitProgress(done, total, out.lastEmit, now)
	if emitNow {
		out.lastEmit = now
	}
	elapsed := now.Sub(out.startTime).Seconds()
	var bps float64
	if elapsed > 0 {
		bps = float64(out.bytesSent) / elapsed
	}
	fileName := out.offer.FileName
	totalSize := out.offer.TotalSize
	s.xferMu.Unlock()

	if emitNow {
		emit(s.events, Event{
			Type:        EventTransferProgress,
			PeerName:    s.peerName,
			TransferID:  ack.TransferID,
			FileName:    fileName,
			TotalSize:   totalSize,
			TotalChunks: total,
			ChunksDone:  done,
			BytesPerSec: bps,
		})
	}
}

func (s *PeerSession) handleTransferCommit(f protocol.Frame) {
	var commit protocol.TransferCommitPayload
	if err := protocol.DecodeJSON(f, &commit); err != nil {
		s.sendError(protocol.ErrCodeBadFrame, "invalid TRANSFER_COMMIT payload")
		return
	}

	s.xferMu.Lock()
	in := s.inXfer
	s.xferMu.Unlock()
	if in == nil || in.meta.TransferID != commit.TransferID {
		return
	}

	in.mu.Lock()
	finalPath, err := in.staging.Commit()
	in.mu.Unlock()
	if err != nil {
		s.sendError(protocol.ErrCodeChecksumMismatch, err.Error())
		emit(s.events, Event{
			Type:       EventError,
			TransferID: commit.TransferID,
			Err:        err,
			Reason:     err.Error(),
		})
		return
	}

	s.xferMu.Lock()
	s.inXfer = nil
	s.transferActive.Store(false)
	s.xferMu.Unlock()

	doneFrame, err := protocol.NewJSONFrame(protocol.MsgTransferDone, protocol.TransferDonePayload{
		TransferID: commit.TransferID,
		FinalPath:  finalPath,
		FileSHA256: in.meta.FileSHA256,
	})
	if err == nil {
		_ = s.enqueueCtrl(doneFrame)
	}
	emit(s.events, Event{
		Type:        EventTransferDone,
		PeerName:    s.peerName,
		TransferID:  commit.TransferID,
		FileName:    in.meta.FileName,
		FinalPath:   finalPath,
		TotalSize:   in.meta.TotalSize,
		TotalChunks: in.meta.TotalChunks,
		ChunksDone:  in.meta.TotalChunks,
	})
}

func (s *PeerSession) handleTransferDone(f protocol.Frame) {
	var done protocol.TransferDonePayload
	if err := protocol.DecodeJSON(f, &done); err != nil {
		return
	}

	s.xferMu.Lock()
	out := s.outXfer
	if out == nil || out.offer.TransferID != done.TransferID {
		s.xferMu.Unlock()
		return
	}
	s.outXfer = nil
	s.transferActive.Store(false)
	s.xferMu.Unlock()

	if out.cancel != nil {
		out.cancel()
	}
	if out.streaming {
		<-out.streamDone
	}
	if out.file != nil {
		_ = out.file.Close()
	}

	emit(s.events, Event{
		Type:        EventTransferDone,
		PeerName:    s.peerName,
		TransferID:  done.TransferID,
		FileName:    out.offer.FileName,
		FinalPath:   done.FinalPath,
		TotalSize:   out.offer.TotalSize,
		TotalChunks: out.offer.TotalChunks,
		ChunksDone:  out.offer.TotalChunks,
	})
}

func (s *PeerSession) handleTransferAbort(f protocol.Frame) {
	var ab protocol.TransferAbortPayload
	if err := protocol.DecodeJSON(f, &ab); err != nil {
		return
	}

	s.xferMu.Lock()
	out := s.outXfer
	in := s.inXfer
	pending := s.pendingOffer
	switch {
	case out != nil && out.offer.TransferID == ab.TransferID:
		s.outXfer = nil
		s.transferActive.Store(false)
	case in != nil && in.meta.TransferID == ab.TransferID:
		s.inXfer = nil
		s.transferActive.Store(false)
	case pending != nil && pending.TransferID == ab.TransferID:
		s.pendingOffer = nil
		out = nil
		in = nil
	default:
		s.xferMu.Unlock()
		return
	}
	s.xferMu.Unlock()

	if out != nil {
		if out.cancel != nil {
			out.cancel()
		}
		if out.streaming {
			<-out.streamDone
		}
		if out.file != nil {
			_ = out.file.Close()
		}
	}
	if in != nil && in.staging != nil {
		in.mu.Lock()
		if ab.Rollback {
			_ = in.staging.Rollback()
		} else {
			_ = in.staging.Pause()
		}
		in.mu.Unlock()
	}

	ackFrame, err := protocol.NewJSONFrame(protocol.MsgTransferAborted, protocol.TransferAbortedPayload{
		TransferID: ab.TransferID,
		Rollback:   ab.Rollback,
	})
	if err == nil {
		_ = s.enqueueCtrl(ackFrame)
	}
	emit(s.events, Event{
		Type:       EventTransferAborted,
		PeerName:   s.peerName,
		TransferID: ab.TransferID,
		Rollback:   ab.Rollback,
		Reason:     ab.Reason,
	})
}

func (s *PeerSession) handleTransferAborted(f protocol.Frame) {
	var ab protocol.TransferAbortedPayload
	if err := protocol.DecodeJSON(f, &ab); err != nil {
		return
	}
	emit(s.events, Event{
		Type:       EventTransferAborted,
		PeerName:   s.peerName,
		TransferID: ab.TransferID,
		Rollback:   ab.Rollback,
		Reason:     "peer confirmed",
	})
}

func shouldEmitProgress(done, total uint64, lastEmit, now time.Time) bool {
	if total <= 20 || done <= 1 || done >= total {
		return true
	}
	return now.Sub(lastEmit) >= 200*time.Millisecond
}
