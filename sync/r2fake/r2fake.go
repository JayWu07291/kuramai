package r2fake

import (
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	gosync "sync"
	"time"
)

type Object struct {
	Body         []byte
	LastModified time.Time
}

type Server struct {
	*httptest.Server
	Bucket   string
	PageSize int

	mu             gosync.Mutex
	accessKeyID    string
	objects        map[string]Object
	now            func() time.Time
	conflictStatus int
	denyDelete     bool
	requests       []string
}

func New(bucket, accessKeyID string, now func() time.Time) *Server {
	s := &Server{Bucket: bucket, PageSize: 1000, accessKeyID: accessKeyID, objects: map[string]Object{}, now: now, conflictStatus: http.StatusPreconditionFailed}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

func NewUnresponsiveServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
}

func (s *Server) SetAccessKeyID(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.accessKeyID = id
}

func (s *Server) SetConflictStatus(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conflictStatus = status
}

func (s *Server) SetDenyDelete(deny bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.denyDelete = deny
}

func (s *Server) Put(key string, obj Object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = obj
}

func (s *Server) Get(key string) (Object, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objects[key]
	return o, ok
}

func (s *Server) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]string, 0, len(s.objects))
	for k := range s.objects {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (s *Server) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r.Method+" "+r.URL.RequestURI())
	if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential="+s.accessKeyID+"/") || r.Header.Get("X-Amz-Date") == "" {
		http.Error(w, "AccessDenied", http.StatusForbidden)
		return
	}
	key, ok := strings.CutPrefix(r.URL.Path, "/"+s.Bucket+"/")
	if !ok {
		http.Error(w, "NoSuchBucket", http.StatusNotFound)
		return
	}
	switch {
	case r.Method == http.MethodGet && key == "" && r.URL.Query().Get("list-type") == "2":
		s.list(w, r)
	case r.Method == http.MethodPut:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if _, exists := s.objects[key]; exists && r.Header.Get("If-None-Match") == "*" {
			http.Error(w, "PreconditionFailed", s.conflictStatus)
			return
		}
		s.objects[key] = Object{Body: body, LastModified: s.now()}
	case r.Method == http.MethodGet:
		obj, exists := s.objects[key]
		if !exists {
			http.Error(w, "NoSuchKey", http.StatusNotFound)
			return
		}
		_, _ = w.Write(obj.Body)
	case r.Method == http.MethodDelete:
		if s.denyDelete {
			http.Error(w, "AccessDenied: object is locked", http.StatusForbidden)
			return
		}
		delete(s.objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "MethodNotAllowed", http.StatusMethodNotAllowed)
	}
}

type listContents struct {
	Key          string `xml:"Key"`
	LastModified string `xml:"LastModified"`
	Size         int    `xml:"Size"`
}

type listResult struct {
	XMLName               xml.Name       `xml:"ListBucketResult"`
	Contents              []listContents `xml:"Contents"`
	IsTruncated           bool           `xml:"IsTruncated"`
	NextContinuationToken string         `xml:"NextContinuationToken,omitempty"`
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	prefix := r.URL.Query().Get("prefix")
	cursor := r.URL.Query().Get("start-after")
	if tok := r.URL.Query().Get("continuation-token"); tok != "" {
		cursor = tok
	}
	var keys []string
	for k := range s.objects {
		if strings.HasPrefix(k, prefix) && (cursor == "" || k > cursor) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	end := min(s.PageSize, len(keys))
	res := listResult{IsTruncated: end < len(keys)}
	if res.IsTruncated && end > 0 {
		res.NextContinuationToken = keys[end-1]
	}
	for _, k := range keys[:end] {
		o := s.objects[k]
		res.Contents = append(res.Contents, listContents{Key: k, LastModified: o.LastModified.UTC().Format("2006-01-02T15:04:05.000Z"), Size: len(o.Body)})
	}
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(res)
}
