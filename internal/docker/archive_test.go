package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
)

func TestPutArchiveAndPreflight(t *testing.T) {
	var checked []string
	var headers []*tar.Header
	var contents []string
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		switch request.Method {
		case http.MethodHead:
			filename := request.URL.Query().Get("path")
			checked = append(checked, filename)
			if filename == "/" || filename == "/etc" {
				statHeader(t, writer, container.PathStat{Mode: os.ModeDir | 0755})
			} else {
				writer.WriteHeader(http.StatusNotFound)
			}
		case http.MethodPut:
			if request.URL.Query().Get("path") != "/" || request.URL.Query().Get("copyUIDGID") != "" || request.URL.Query().Get("noOverwriteDirNonDir") != "true" {
				t.Errorf("unsafe copy options: %s", request.URL.RawQuery)
			}
			reader := tar.NewReader(request.Body)
			for {
				header, err := reader.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Error(err)
					return
				}
				headers = append(headers, header)
				data, _ := io.ReadAll(reader)
				contents = append(contents, string(data))
			}
		default:
			t.Errorf("unexpected method %s", request.Method)
		}
	})
	err := adapter.Put(context.Background(), "target", []File{
		{Path: "/etc/new/deeper/cert.pem", Data: []byte("cert"), Mode: 0640, UID: 33, GID: 44},
		{Path: "/etc/new/key.pem", Data: []byte("key"), Mode: 0600, UID: 33, GID: 44},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(checked, []string{"/", "/etc", "/etc/new", "/etc/new/deeper", "/etc/new/deeper/cert.pem", "/etc/new/key.pem"}) {
		t.Fatalf("checks %v", checked)
	}
	if len(headers) != 4 {
		t.Fatalf("headers %v", headers)
	}
	expectedNames := []string{"etc/new/", "etc/new/deeper/", "etc/new/deeper/cert.pem", "etc/new/key.pem"}
	for index, header := range headers {
		if header.Name != expectedNames[index] || header.Uid != 33 || header.Gid != 44 {
			t.Errorf("header %d: %+v", index, header)
		}
		if index < 2 && (header.Typeflag != tar.TypeDir || header.Mode != 0755) {
			t.Errorf("directory header %+v", header)
		}
	}
	if headers[2].Mode != 0640 || headers[3].Mode != 0600 || contents[2] != "cert" || contents[3] != "key" {
		t.Fatalf("file mode/data mismatch: %v", contents)
	}
}

func TestSymlinkAtEveryPathRejected(t *testing.T) {
	for _, linked := range []string{"/", "/etc", "/etc/tls", "/etc/tls/cert.pem"} {
		for _, operation := range []string{"put", "read"} {
			t.Run(operation+linked, func(t *testing.T) {
				adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
					if request.Method != http.MethodHead {
						t.Error("copy happened after symlink")
					}
					mode := os.ModeDir | 0755
					if request.URL.Query().Get("path") == linked {
						statHeader(t, writer, container.PathStat{Mode: os.ModeSymlink | 0777, LinkTarget: "/escape"})
						return
					}
					if request.URL.Query().Get("path") == "/etc/tls/cert.pem" {
						mode = 0600
					}
					statHeader(t, writer, container.PathStat{Mode: mode})
				})
				var err error
				if operation == "put" {
					err = adapter.Put(context.Background(), "target", []File{{Path: "/etc/tls/cert.pem", Mode: 0600}})
				} else {
					_, err = adapter.Read(context.Background(), "target", "/etc/tls/cert.pem")
				}
				if err == nil || !strings.Contains(err.Error(), "symbolic link") {
					t.Fatalf("expected symlink error: %v", err)
				}
			})
		}
	}
}

func TestPutRejectsInvalidInputBeforeRequests(t *testing.T) {
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		t.Error("invalid input made a remote request")
	})
	for _, filename := range []string{"relative", "/", "/a/../b", "/a/./b", "/a/", "/a\\b", "/a\x00b"} {
		if err := adapter.Put(context.Background(), "target", []File{{Path: filename, Mode: 0600}}); err == nil {
			t.Errorf("accepted path %q", filename)
		}
	}
	for _, files := range [][]File{
		{{Path: "/a", Mode: 04755}},
		{{Path: "/a", Mode: 0600, UID: -1}},
		{{Path: "/a", Mode: 0600, GID: -1}},
		{{Path: "/a", Mode: 0600, Data: make([]byte, maxFileSize+1)}},
		{{Path: "/a"}, {Path: "/a"}},
		{{Path: "/a"}, {Path: "/a/b"}},
	} {
		if err := adapter.Put(context.Background(), "target", files); err == nil {
			t.Errorf("accepted invalid files")
		}
	}
}

func TestRejectsNonRegularTargetsAndNonDirectoryAncestors(t *testing.T) {
	for _, test := range []struct {
		stat      container.PathStat
		directory bool
	}{
		{stat: container.PathStat{Mode: os.ModeDir}, directory: false},
		{stat: container.PathStat{Mode: os.ModeNamedPipe}, directory: false},
		{stat: container.PathStat{Mode: 0600}, directory: true},
		{stat: container.PathStat{Mode: 0600, LinkTarget: "/escape"}, directory: false},
	} {
		if err := validateStat(test.stat, test.directory); err == nil {
			t.Errorf("accepted unsafe stat %+v", test)
		}
	}
}

func makeArchive(t *testing.T, headers []*tar.Header, data [][]byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := tar.NewWriter(&buffer)
	for index, header := range headers {
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(data[index]); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestReadArchiveValidation(t *testing.T) {
	regular := &tar.Header{Name: "cert.pem", Typeflag: tar.TypeReg, Size: 4, Mode: 0600}
	good := makeArchive(t, []*tar.Header{regular}, [][]byte{[]byte("cert")})
	tests := []struct {
		name    string
		archive []byte
		stat    container.PathStat
		ok      bool
	}{
		{name: "valid", archive: good, stat: container.PathStat{Size: 4, Mode: 0600}, ok: true},
		{name: "extra", archive: makeArchive(t, []*tar.Header{regular, regular}, [][]byte{[]byte("cert"), []byte("cert")}), stat: container.PathStat{Size: 4}},
		{name: "link", archive: makeArchive(t, []*tar.Header{{Name: "cert.pem", Typeflag: tar.TypeSymlink, Linkname: "/escape"}}, [][]byte{nil})},
		{name: "wrong-name", archive: makeArchive(t, []*tar.Header{{Name: "../cert.pem", Typeflag: tar.TypeReg, Size: 4}}, [][]byte{[]byte("cert")})},
		{name: "truncated", archive: good[:514], stat: container.PathStat{Size: 4}},
		{name: "oversized-stat", archive: good, stat: container.PathStat{Size: maxFileSize + 1}},
		{name: "response-symlink", archive: good, stat: container.PathStat{Mode: os.ModeSymlink, LinkTarget: "/elsewhere"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
				if request.Method == http.MethodHead {
					mode := os.ModeDir | 0755
					if request.URL.Query().Get("path") == "/etc/cert.pem" {
						mode = 0600
					}
					statHeader(t, writer, container.PathStat{Mode: mode})
					return
				}
				statHeader(t, writer, test.stat)
				_, _ = writer.Write(test.archive)
			})
			data, err := adapter.Read(context.Background(), "target", "/etc/cert.pem")
			if test.ok && (err != nil || string(data) != "cert") {
				t.Fatalf("read %q: %v", data, err)
			}
			if !test.ok && err == nil {
				t.Fatal("accepted unsafe archive")
			}
		})
	}
}

func TestReadExactlyLimit(t *testing.T) {
	content := bytes.Repeat([]byte("x"), maxFileSize)
	archive := makeArchive(t, []*tar.Header{{Name: "cert.pem", Typeflag: tar.TypeReg, Size: maxFileSize}}, [][]byte{content})
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodHead {
			mode := os.FileMode(0600)
			if request.URL.Query().Get("path") == "/" {
				mode = os.ModeDir | 0755
			}
			statHeader(t, writer, container.PathStat{Mode: mode, Size: maxFileSize})
			return
		}
		statHeader(t, writer, container.PathStat{Size: maxFileSize})
		_, _ = writer.Write(archive)
	})
	data, err := adapter.Read(context.Background(), "target", "/cert.pem")
	if err != nil || !bytes.Equal(data, content) {
		t.Fatalf("read exact limit length %d: %v", len(data), err)
	}
}
