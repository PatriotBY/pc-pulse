package main

import (
	"encoding/binary"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGPULoads(t *testing.T) {
	g := gpuLoads(map[string]float64{
		"pid_1_luid_0x00000000_0x0000C5B6_phys_0_eng_0_engtype_3D":          30,
		"pid_2_luid_0x00000000_0x0000C5B6_phys_0_eng_0_engtype_3D":          25,
		"pid_2_luid_0x00000000_0x0000C5B6_phys_0_eng_4_engtype_3D":          10,
		"pid_2_luid_0x00000000_0x0000C5B6_phys_0_eng_3_engtype_VideoDecode": 40,
		"pid_9_luid_0x00000000_0x0000AAAA_phys_0_eng_0_engtype_3D":          140,
		"luid_0x00000000_0x0000C5B6_phys_0":                                 5,
	})
	a := g["0x00000000_0x0000c5b6"]
	if a.util != 55 || len(a.engines) != 2 || a.engines[0] != (Engine{"3D", 55}) || a.engines[1].Util != 40 {
		t.Fatalf("%+v", a)
	}
	if g["0x00000000_0x0000aaaa"].util != 100 {
		t.Fatal("not capped")
	}
	if l, e, _, ok := parseGPUInstance("luid_0x00000000_0x0000C5B6_phys_0"); !ok || e != "" || l != "0x00000000_0x0000c5b6" {
		t.Fatal(l, e, ok)
	}
}

func TestDiskAndCores(t *testing.T) {
	if id, l, ok := parseDiskInstance("1 C: D:"); id != 1 || l != "C: D:" || !ok {
		t.Fatal(id, l, ok)
	}
	if _, _, ok := parseDiskInstance("_Total"); ok {
		t.Fatal("_Total is not a disk")
	}
	total, per := perCore(map[string]float64{"_Total": 120, "0,_Total": 9, "0,10": 3, "0,2": 2, "1,0": 4, "0,0": math.NaN()})
	if total != 100 || len(per) != 4 || per[0] != 0 || per[1] != 2 || per[2] != 3 || per[3] != 4 {
		t.Fatal(total, per)
	}
}

func TestSMBIOS(t *testing.T) {
	mod := func(mb uint16, ext uint32) []byte {
		b := make([]byte, 0x28)
		b[0], b[1], b[0x0E], b[0x12] = 17, 0x28, 0x09, 0x22
		binary.LittleEndian.PutUint16(b[0x0C:], mb)
		binary.LittleEndian.PutUint32(b[0x1C:], ext)
		binary.LittleEndian.PutUint16(b[0x15:], 5600)
		binary.LittleEndian.PutUint16(b[0x20:], 4800)
		return append(b, "DIMM 1\x00Maker\x00\x00"...)
	}
	tbl := append([]byte{0, 4, 0, 0, 0, 0}, mod(16384, 0)...)
	tbl = append(tbl, mod(0, 0)...)
	tbl = append(tbl, mod(0x7FFF, 32768)...)
	m := parseSMBIOS(append(tbl, 127, 4, 0, 0, 0, 0))
	if m.Slots != 3 || m.SlotsUsed != 2 || m.Installed != 48<<30 || m.MTs != 4800 || m.Kind != "DDR5" || m.Form != "DIMM" {
		t.Fatalf("%+v", m)
	}
	for i := range tbl { // damaged tables must not crash the program
		parseSMBIOS(tbl[:i])
		parseSMBIOS(tbl[i:])
	}
}

func get(h http.Handler, remote, host, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "http://"+host+path, nil)
	r.RemoteAddr = remote
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAccess(t *testing.T) {
	hub := newHub("SECRET", 8787)
	h := hub.handler()
	for _, c := range []struct {
		remote, host, path string
		want               int
	}{
		{"192.168.1.5:1", "192.168.1.2:8787", "/k/SECRET/", 200},
		{"192.168.1.5:1", "192.168.1.2:8787", "/k/SECRET/app.js", 200},
		{"100.100.1.5:1", "100.90.1.2:8787", "/k/SECRET/", 200},
		{"192.168.1.5:1", "192.168.1.2:8787", "/k/WRONG/", 404},
		{"192.168.1.5:1", "192.168.1.2:8787", "/k/WRONG/events", 404},
		{"192.168.1.5:1", "192.168.1.2:8787", "/k/SECRET/pair.html", 404},
		{"192.168.1.5:1", "192.168.1.2:8787", "/", 404},
		{"192.168.1.5:1", "192.168.1.2:8787", "/pair", 404},
		{"192.168.1.5:1", "127.0.0.1:8787", "/pair", 404},
		{"127.0.0.1:1", "evil.example:8787", "/pair", 404},
		{"127.0.0.1:1", "127.0.0.1:8787", "/pair", 200},
		{"8.8.8.8:1", "192.168.1.2:8787", "/k/SECRET/", 403},
	} {
		w := get(h, c.remote, c.host, c.path)
		if w.Code != c.want {
			t.Errorf("%v: got %d", c, w.Code)
		}
		if c.want != 200 && strings.Contains(w.Body.String(), "SECRET") {
			t.Errorf("%v: secret leaked", c)
		}
	}
	c, _, _ := hub.subscribe()
	hub.setKey("NEXT")
	if _, open := <-c; open {
		t.Error("old phone still connected after the key changed")
	}
	if get(h, "192.168.1.5:1", "x", "/k/SECRET/").Code != 404 {
		t.Error("old key still works")
	}
}

func TestStream(t *testing.T) {
	hub := newHub("K", 1)
	hub.publish(Snapshot{T: 1})
	s := httptest.NewServer(hub.handler())
	defer s.Close()
	r, err := http.Get(s.URL + "/k/K/events")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	buf := make([]byte, 65536)
	n, _ := r.Body.Read(buf)
	if !strings.HasPrefix(string(buf[:n]), "event: history\ndata: [{\"t\":1") {
		t.Fatalf("%q", buf[:n])
	}
	time.Sleep(20 * time.Millisecond)
	hub.publish(Snapshot{T: 2})
	n, _ = r.Body.Read(buf)
	if !strings.HasPrefix(string(buf[:n]), "event: tick\ndata: {\"t\":2") {
		t.Fatalf("%q", buf[:n])
	}
	for i := range 200 {
		hub.publish(Snapshot{T: int64(i)})
	}
	if len(hub.history) != historyLen {
		t.Fatal(len(hub.history))
	}
}

func TestConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a", "config.json")
	c := Config{Port: 5, Key: newKey()}
	if err := c.save(p); err != nil {
		t.Fatal(err)
	}
	if got, err := loadConfig(p); err != nil || got != c {
		t.Fatal(got, err)
	}
	if len(c.Key) < 26 {
		t.Fatal("key too short")
	}
}
