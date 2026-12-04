package aidownload

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeRemote struct {
	objects map[string]RemoteObject
	data    map[string][]byte
}

func (f *fakeRemote) Put(_ context.Context, key, _ string, data []byte) error {
	f.objects[key], f.data[key] = RemoteObject{Key: key, Modified: time.Now()}, data
	return nil
}
func (f *fakeRemote) Get(_ context.Context, key string) ([]byte, error) { return f.data[key], nil }
func (f *fakeRemote) Delete(_ context.Context, key string) error {
	delete(f.objects, key)
	delete(f.data, key)
	return nil
}
func (f *fakeRemote) List(_ context.Context, prefix string) ([]RemoteObject, error) {
	out := []RemoteObject{}
	for k, o := range f.objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, o)
		}
	}
	return out, nil
}

func TestRemoteSaveOpenSweep(t *testing.T) {
	ctx := context.Background()
	remote := &fakeRemote{objects: map[string]RemoteObject{}, data: map[string][]byte{}}
	s := New(t.TempDir(), time.Hour, time.Minute, 0, "https://api.test", nil)
	s.Remote = func(context.Context) Remote { return remote }

	url, id, err := s.Save(ctx, "u1", "../report.pdf", []byte("pdf"))
	if err != nil || !strings.HasSuffix(url, "/v1/ai-downloads/"+id) {
		t.Fatalf("save: %v %s", err, url)
	}
	f, err := s.Open(ctx, id)
	if err != nil || string(f.Data) != "pdf" || f.Name != "report.pdf" || f.ContentType != "application/pdf" || f.Path != "" {
		t.Fatalf("open: %v %+v", err, f)
	}
	if _, err := s.Open(ctx, "u1-ttl-deadbeef"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}

	// expired: refused and removed, then swept
	key := id + "/report.pdf"
	remote.objects[key] = RemoteObject{Key: key, Modified: time.Now().Add(-2 * time.Hour)}
	if _, err := s.Open(ctx, id); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired: %v", err)
	}
	_, id2, _ := s.Save(ctx, "u1", "a.csv", []byte("x"))
	k2 := id2 + "/a.csv"
	remote.objects[k2] = RemoteObject{Key: k2, Modified: time.Now().Add(-2 * time.Hour)}
	if n, err := s.Sweep(ctx); err != nil || n != 1 || len(remote.objects) != 0 {
		t.Fatalf("sweep: %d %v %v", n, err, remote.objects)
	}
}

func TestDiskStillServedAfterSwitch(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir(), time.Hour, time.Minute, 0, "https://api.test", nil)
	_, id, err := s.Save(ctx, "u1", "r.pdf", []byte("pdf"))
	if err != nil {
		t.Fatal(err)
	}
	s.Remote = func(context.Context) Remote {
		return &fakeRemote{objects: map[string]RemoteObject{}, data: map[string][]byte{}}
	}
	f, err := s.Open(ctx, id)
	if err != nil || f.Path == "" || f.Name != "r.pdf" {
		t.Fatalf("disk file after the switch: %v %+v", err, f)
	}
}
