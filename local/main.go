// Command local runs the BoomBoomPaste serverless pipeline on your own machine,
// with no AWS account and no cost. It emulates the four cloud stages
// (upload -> classify -> resize -> store) in one process and logs each stage so
// you can demo the pipeline live. The resize stage calls the EXACT same
// boomboompaste/internal/pipeline engine used by the desktop app and the real
// AWS Lambda — one engine, two runtimes.
//
//	cd serverless/local && go run .
//	# then open http://localhost:8080
//
// Every uploaded file and its processed output are written under ./_store so a
// judge can inspect them afterwards. Nothing leaves your machine.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"boomboompaste/internal/pipeline"
	"boomboompaste/serverless/internal/classify"
)

type job struct {
	ID           string           `json:"id"`
	FileName     string           `json:"fileName"`
	Rule         string           `json:"rule"`
	AutoRule     bool             `json:"autoRule"`
	Class        string           `json:"class,omitempty"`
	ClassReason  string           `json:"classReason,omitempty"`
	ClassConf    float64          `json:"classConfidence,omitempty"`
	Status       string           `json:"status"`
	Error        string           `json:"error,omitempty"`
	OutputName   string           `json:"outputName,omitempty"`
	OutputWidth  int              `json:"outputWidth,omitempty"`
	OutputHeight int              `json:"outputHeight,omitempty"`
	OutputBytes  int              `json:"outputBytes,omitempty"`
	OutputFormat string           `json:"outputFormat,omitempty"`
	AllPassed    bool             `json:"allPassed"`
	Checks       []map[string]any `json:"checks,omitempty"`
	Stages       []stageLog       `json:"stages"`
	DownloadURL  string           `json:"downloadUrl,omitempty"`
}

type stageLog struct {
	Name   string `json:"name"`
	Detail string `json:"detail"`
	Millis int64  `json:"ms"`
}

type store struct {
	mu   sync.Mutex
	jobs map[string]*job
	dir  string
	proc *pipeline.Processor
}

func main() {
	addr := envOr("ADDR", ":8080")
	dir := envOr("STORE_DIR", "_store")
	if err := os.MkdirAll(filepath.Join(dir, "processed"), 0o755); err != nil {
		log.Fatalf("store dir: %v", err)
	}

	// nil upscaler: on a server there is no Vulkan GPU, so the pipeline skips the
	// Upscayl stage and still produces a fully rule-compliant file. The desktop
	// app passes a real *upscayl.Runner here instead.
	s := &store{
		jobs: map[string]*job{},
		dir:  dir,
		proc: pipeline.NewProcessor(nil, filepath.Join(dir, "processed")),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/upload", s.handleUpload)
	mux.HandleFunc("/api/result/", s.handleResult)
	mux.HandleFunc("/download/", s.handleDownload)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	mux.HandleFunc("/", serveIndex)

	log.Printf("BoomBoomPaste serverless emulator on http://localhost%s  (store: %s)", addr, dir)
	log.Fatal(http.ListenAndServe(addr, logReq(mux)))
}

// handleUpload is the whole pipeline in one request, with each cloud stage timed
// and logged, mirroring: API Gateway upload -> Lambda classify -> Lambda resize
// -> S3/DynamoDB store.
func (s *store) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "parse form: %v", err)
		return
	}
	file, hdr, err := r.FormFile("image")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "need an 'image' file: %v", err)
		return
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read upload: %v", err)
		return
	}

	id := newID()
	rule := strings.TrimSpace(r.FormValue("rule"))
	j := &job{
		ID:       id,
		FileName: hdr.Filename,
		Rule:     rule,
		Status:   "processing",
		Stages:   []stageLog{},
	}

	// ---- STAGE 1: upload (store raw object) ----
	t0 := time.Now()
	rawPath := filepath.Join(s.dir, id+"_"+safeName(hdr.Filename))
	_ = os.WriteFile(rawPath, data, 0o644)
	j.logStage("upload", fmt.Sprintf("received %s (%d bytes)", hdr.Filename, len(data)), t0)

	// ---- STAGE 2: classify (only if no explicit rule was given) ----
	if rule == "" {
		t1 := time.Now()
		cls, cerr := classify.Heuristic(data)
		if cerr != nil {
			j.logStage("classify", "failed: "+cerr.Error(), t1)
			rule = "512x512 <=200kb webp" // safe fallback
		} else {
			rule = cls.Rule
			j.AutoRule = true
			j.Class = string(cls.Class)
			j.ClassReason = cls.Reason
			j.ClassConf = cls.Confidence
			j.logStage("classify", fmt.Sprintf("%s (%.0f%%) -> rule %q :: %s",
				cls.Class, cls.Confidence*100, cls.Rule, cls.Reason), t1)
		}
		j.Rule = rule
	} else {
		j.logStage("classify", "skipped (explicit rule provided)", time.Now())
	}

	// ---- STAGE 3: resize (the shared engine) ----
	t2 := time.Now()
	res, perr := s.proc.Process(context.Background(), pipeline.Request{
		InputBytes: data,
		FileName:   hdr.Filename,
		RuleText:   rule,
	})
	if perr != nil {
		j.Status = "error"
		j.Error = perr.Error()
		j.logStage("resize", "failed: "+perr.Error(), t2)
		s.save(j)
		writeJSON(w, http.StatusUnprocessableEntity, j)
		return
	}
	j.logStage("resize", fmt.Sprintf("%dx%d, %d bytes, %s, q=%d, upscale=%v",
		res.OutputWidth, res.OutputHeight, res.OutputBytes, res.OutputFormat, res.QualityUsed, res.Upscaled), t2)

	// ---- STAGE 4: store (processed object + metadata) ----
	t3 := time.Now()
	outName := fmt.Sprintf("%s.%s", id, res.OutputFormat)
	outPath := filepath.Join(s.dir, "processed", outName)
	if err := os.WriteFile(outPath, res.EncodedBytes, 0o644); err != nil {
		j.Status = "error"
		j.Error = "store: " + err.Error()
		s.save(j)
		writeJSON(w, http.StatusInternalServerError, j)
		return
	}
	j.logStage("store", "wrote processed/"+outName, t3)

	j.Status = "done"
	j.OutputName = outName
	j.OutputWidth = res.OutputWidth
	j.OutputHeight = res.OutputHeight
	j.OutputBytes = res.OutputBytes
	j.OutputFormat = res.OutputFormat
	j.AllPassed = res.AllPassed
	j.DownloadURL = "/download/" + id
	for _, c := range res.Checks {
		j.Checks = append(j.Checks, map[string]any{
			"label": c.Label, "detail": c.Detail, "passed": c.Passed,
		})
	}
	s.save(j)
	writeJSON(w, http.StatusOK, j)
}

func (s *store) handleResult(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/result/")
	s.mu.Lock()
	j, ok := s.jobs[id]
	s.mu.Unlock()
	if !ok {
		http.Error(w, "unknown job", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, j)
}

func (s *store) handleDownload(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/download/")
	s.mu.Lock()
	j, ok := s.jobs[id]
	s.mu.Unlock()
	if !ok || j.OutputName == "" {
		http.Error(w, "not ready", http.StatusNotFound)
		return
	}
	p := filepath.Join(s.dir, "processed", j.OutputName)
	w.Header().Set("Content-Disposition", "attachment; filename="+j.OutputName)
	http.ServeFile(w, r, p)
}

func (s *store) save(j *job) {
	s.mu.Lock()
	s.jobs[j.ID] = j
	s.mu.Unlock()
}

func (j *job) logStage(name, detail string, since time.Time) {
	ms := time.Since(since).Milliseconds()
	j.Stages = append(j.Stages, stageLog{Name: name, Detail: detail, Millis: ms})
	log.Printf("[%s] %s (%dms)", name, detail, ms)
}

// ---- small helpers ----

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, format string, args ...any) {
	writeJSON(w, code, map[string]string{"error": fmt.Sprintf(format, args...)})
}

func logReq(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
}

func serveIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	// index.html sits next to this binary's source; try a couple of locations.
	for _, p := range []string{"index.html", filepath.Join("..", "web", "index.html"), "web/index.html"} {
		if b, err := os.ReadFile(p); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(b)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	io.WriteString(w, fallbackHTML)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func safeName(n string) string {
	n = filepath.Base(n)
	n = strings.ReplaceAll(n, " ", "_")
	return n
}

func newID() string {
	return fmt.Sprintf("job_%d", time.Now().UnixNano())
}

const fallbackHTML = `<!doctype html><meta charset=utf-8><title>BoomBoomPaste</title>
<body style="font-family:system-ui;max-width:640px;margin:40px auto">
<h2>BoomBoomPaste serverless emulator</h2>
<p>Put <code>serverless/web/index.html</code> next to the binary, or run from
<code>serverless/local</code>. API: <code>POST /api/upload</code> (multipart:
<code>image</code>, optional <code>rule</code>).</p></body>`
