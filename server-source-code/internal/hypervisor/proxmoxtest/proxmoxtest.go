// Package proxmoxtest is a small stand-in for the Proxmox VE API.
package proxmoxtest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"
)

// The API token the server accepts.
const (
	TokenID = "patchmon@pve!snapshots"
	Secret  = "0b5a9f4e-1111-2222-3333-444455556666"
)

// Guest is a VM or a container.
type Guest struct {
	Node      string
	Type      string // qemu or lxc
	Name      string
	MAC       string
	Template  bool
	Lock      string // such as "backup"
	Snapshots []string
}

type task struct {
	end    func() string
	result string
}

// Server is the stand-in. Hold Mu to change Guests.
type Server struct {
	*httptest.Server
	Mu     sync.Mutex
	Guests map[int]*Guest
	// Hold keeps tasks running.
	Hold bool
	// Fail makes tasks end with this error.
	Fail  string
	tasks map[string]*task
}

// New starts a server with a self-signed certificate, stopped when the test ends.
func New(t testing.TB, guests map[int]*Guest) *Server {
	s := &Server{Guests: guests, tasks: map[string]*task{}}
	s.Server = httptest.NewTLSServer(s.Handler())
	t.Cleanup(s.Close)
	return s
}

// Fingerprint is the SHA-256 hash of the certificate.
func (s *Server) Fingerprint() string {
	sum := sha256.Sum256(s.Certificate().Raw)
	return hex.EncodeToString(sum[:])
}

// Handler serves the part of the API that Patchhaven uses.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	if s.tasks == nil {
		s.tasks = map[string]*task{}
	}
	const guest = "/api2/json/nodes/{node}/{type}/{vmid}"
	mux.HandleFunc("GET /api2/json/cluster/resources", func(w http.ResponseWriter, _ *http.Request) {
		list := []map[string]any{}
		for id, g := range s.Guests {
			template := 0
			if g.Template {
				template = 1
			}
			list = append(list, map[string]any{"vmid": id, "node": g.Node, "type": g.Type, "name": g.Name, "template": template})
		}
		reply(w, list)
	})
	mux.HandleFunc("GET "+guest+"/config", s.guest(func(w http.ResponseWriter, _ *http.Request, g *Guest) {
		net := "virtio=" + g.MAC + ",bridge=vmbr0,firewall=1"
		if g.Type == "lxc" {
			net = "name=eth0,bridge=vmbr0,hwaddr=" + g.MAC + ",ip=dhcp,type=veth"
		}
		reply(w, map[string]any{"name": g.Name, "memory": 2048, "net0": net})
	}))
	mux.HandleFunc("GET "+guest+"/snapshot", s.guest(func(w http.ResponseWriter, _ *http.Request, g *Guest) {
		list := []map[string]any{{"name": "current"}}
		for _, name := range g.Snapshots {
			list = append(list, map[string]any{"name": name})
		}
		reply(w, list)
	}))
	mux.HandleFunc("POST "+guest+"/snapshot", s.guest(func(w http.ResponseWriter, r *http.Request, g *Guest) {
		name := r.FormValue("snapname")
		s.start(w, g, func() { g.Snapshots = append(g.Snapshots, name) })
	}))
	mux.HandleFunc("DELETE "+guest+"/snapshot/{name}", s.guest(func(w http.ResponseWriter, r *http.Request, g *Guest) {
		name := r.PathValue("name")
		s.start(w, g, func() { g.Snapshots = slices.DeleteFunc(g.Snapshots, func(n string) bool { return n == name }) })
	}))
	mux.HandleFunc("GET /api2/json/nodes/{node}/tasks/{upid}/status", func(w http.ResponseWriter, r *http.Request) {
		t := s.tasks[r.PathValue("upid")]
		switch {
		case t == nil:
			fail(w, "no such task")
		case s.Hold && t.result == "":
			reply(w, map[string]any{"status": "running"})
		default:
			if t.result == "" {
				t.result = t.end()
			}
			reply(w, map[string]any{"status": "stopped", "exitstatus": t.result})
		}
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Mu.Lock()
		defer s.Mu.Unlock()
		if r.Header.Get("Authorization") != "PVEAPIToken="+TokenID+"="+Secret {
			http.Error(w, "", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) guest(next func(http.ResponseWriter, *http.Request, *Guest)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("vmid"))
		g := s.Guests[id]
		if g == nil || g.Node != r.PathValue("node") || g.Type != r.PathValue("type") {
			fail(w, "Configuration file does not exist")
			return
		}
		next(w, r, g)
	}
}

func (s *Server) start(w http.ResponseWriter, g *Guest, apply func()) {
	upid := fmt.Sprintf("UPID:%s:%08X:0:0:qmsnapshot:100:%s:", g.Node, len(s.tasks)+1, TokenID)
	s.tasks[upid] = &task{end: func() string {
		switch {
		case g.Lock != "":
			return "VM is locked (" + g.Lock + ")"
		case s.Fail != "":
			return s.Fail
		}
		apply()
		return "OK"
	}}
	reply(w, upid)
}

func reply(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

func fail(w http.ResponseWriter, message string) {
	http.Error(w, `{"data":null,"message":"`+message+`"}`, http.StatusInternalServerError)
}
