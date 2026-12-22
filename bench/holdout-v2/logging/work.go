package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"holdoutv2/harness"
)

const batch = 50

var spec = harness.Spec{Name: "logging", Data: "testdata/requests.jsonl", Ops: 20000, Warmup: 1000, Load: load}

type request struct {
	ID         string   `json:"id"`
	Method     string   `json:"method"`
	Path       string   `json:"path"`
	Status     int      `json:"status"`
	DurationUS int      `json:"duration_us"`
	Bytes      int64    `json:"bytes"`
	UserAgent  string   `json:"user_agent"`
	Tags       []string `json:"tags"`
}

// service writes structured access logs for batches of requests.
type service struct {
	requests []request
	logger   *zap.Logger
	out      redirect

	hand   bool
	fields []zap.Field
}

type redirect struct{ w io.Writer }

func (r *redirect) Write(p []byte) (int, error) { return r.w.Write(p) }
func (r *redirect) Sync() error                 { return nil }

// fixedClock keeps timestamps, and therefore output, deterministic.
type fixedClock struct{}

func (fixedClock) Now() time.Time                         { return time.Unix(1790000000, 0).UTC() }
func (fixedClock) NewTicker(d time.Duration) *time.Ticker { return time.NewTicker(d) }

func load(mode, data string) (harness.Workload, error) {
	f, err := os.Open(data)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	s := &service{hand: mode == "hand"}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r request
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, err
		}
		s.requests = append(s.requests, r)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(s.requests)%batch != 0 {
		return nil, fmt.Errorf("request count %d is not a multiple of %d", len(s.requests), batch)
	}
	cfg := zap.NewProductionEncoderConfig()
	cfg.EncodeTime = zapcore.ISO8601TimeEncoder
	core := zapcore.NewCore(zapcore.NewJSONEncoder(cfg), &s.out, zapcore.InfoLevel)
	s.logger = zap.New(core, zap.WithClock(fixedClock{}))
	return s, nil
}

func (s *service) Inputs() int { return len(s.requests) / batch }

func (s *service) Op(i int, w io.Writer) error {
	s.out.w = w
	log := s.logger.With(zap.String("component", "http"), zap.Int("batch", i))
	for j := range s.requests[i*batch : (i+1)*batch] {
		r := &s.requests[i*batch+j]
		if s.hand {
			s.logHand(log, r)
		} else {
			logStock(log, r)
		}
	}
	return nil
}

// logStock is the usual zap call: the fields written out at the call site.
func logStock(log *zap.Logger, r *request) {
	if r.Status >= 500 {
		log.Error("request failed",
			zap.String("request_id", r.ID),
			zap.String("method", r.Method),
			zap.String("path", r.Path),
			zap.Int("status", r.Status),
			zap.Duration("duration", time.Duration(r.DurationUS)*time.Microsecond),
			zap.Int64("bytes", r.Bytes),
			zap.String("user_agent", r.UserAgent),
			zap.Strings("tags", r.Tags),
			zap.Error(upstreamError(r)),
		)
		return
	}
	log.Info("request completed",
		zap.String("request_id", r.ID),
		zap.String("method", r.Method),
		zap.String("path", r.Path),
		zap.Int("status", r.Status),
		zap.Duration("duration", time.Duration(r.DurationUS)*time.Microsecond),
		zap.Int64("bytes", r.Bytes),
		zap.String("user_agent", r.UserAgent),
		zap.Strings("tags", r.Tags),
	)
}

// logHand builds the same fields in one retained slice.
func (s *service) logHand(log *zap.Logger, r *request) {
	s.fields = append(s.fields[:0],
		zap.String("request_id", r.ID),
		zap.String("method", r.Method),
		zap.String("path", r.Path),
		zap.Int("status", r.Status),
		zap.Duration("duration", time.Duration(r.DurationUS)*time.Microsecond),
		zap.Int64("bytes", r.Bytes),
		zap.String("user_agent", r.UserAgent),
		zap.Strings("tags", r.Tags),
	)
	if r.Status >= 500 {
		s.fields = append(s.fields, zap.Error(upstreamError(r)))
		log.Error("request failed", s.fields...)
		return
	}
	log.Info("request completed", s.fields...)
}

func upstreamError(r *request) error {
	return fmt.Errorf("upstream returned %d for %s", r.Status, r.Path)
}
