package testsvc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"anidale/internal/platform/media"
	"anidale/internal/platform/mediapb"
	"anidale/internal/platform/storage"
	"anidale/internal/testenv"
)

// ImageMagic — «картинка» для поддельного media: файл с таким началом он «сжимает», остальное отвергает.
const ImageMagic = "TESTIMG"

// Image — содержимое тестовой картинки (у разного body разные файлы).
func Image(body string) *bytes.Reader { return bytes.NewReader([]byte(ImageMagic + body)) }

// FakeMedia — сервис media без Rust: «сжатая» картинка — копия исходника в .webp, имя — хеш содержимого,
// как у настоящего (одинаковые картинки — один файл). Видео принимаются без проверки.
type FakeMedia struct {
	mediapb.UnimplementedMediaServer
	files *storage.Root
	// Images — сколько картинок «сжато»: кэш по хешу не должен звать media повторно.
	Images atomic.Int32
	// Transcodes — сколько видео «сжато».
	Transcodes atomic.Int32
}

// Media поднимает поддельный media на свободном порту и подключает к нему клиент.
func Media(t testing.TB, files *storage.Root) (*media.Client, *FakeMedia) {
	t.Helper()
	fake := &FakeMedia{files: files}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	mediapb.RegisterMediaServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	client, err := media.Dial(lis.Addr().String(), files, testenv.Log())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	return client, fake
}

func (f *FakeMedia) SaveImage(_ context.Context, req *mediapb.SaveImageRequest) (*mediapb.SaveImageResponse, error) {
	data, err := os.ReadFile(f.files.Full(req.Source))
	if err != nil {
		return nil, status.Error(codes.NotFound, err.Error())
	}
	if !bytes.HasPrefix(data, []byte(ImageMagic)) {
		return nil, status.Error(codes.InvalidArgument, "Файл не похож на картинку")
	}
	f.Images.Add(1)
	sum := sha256.Sum256(data)
	h := hex.EncodeToString(sum[:])
	medium := req.Dir + h[:2] + "/" + h
	small := medium + "-s"
	for _, stem := range []string{medium, small} {
		full := f.files.Full(stem + ".webp")
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
	}
	if req.Avatar {
		small = medium
	}
	return &mediapb.SaveImageResponse{Medium: medium, Small: small, Type: "png", Width: 800, Height: 600}, nil
}

func (f *FakeMedia) PrepareVideo(context.Context, *mediapb.PrepareVideoRequest) (*mediapb.PrepareVideoResponse, error) {
	return nil, status.Error(codes.FailedPrecondition, "в тестах ffprobe нет")
}

func (f *FakeMedia) Capabilities(context.Context, *mediapb.CapabilitiesRequest) (*mediapb.CapabilitiesResponse, error) {
	return &mediapb.CapabilitiesResponse{Transcode: true}, nil
}

// BrokenVideo — содержимое ролика, который поддельный media отказывается сжимать.
const BrokenVideo = "BROKEN"

// Transcode «сжимает» видео: совместимая копия, AV1 и HLS рядом с исходником — копии его содержимого.
func (f *FakeMedia) Transcode(_ context.Context, req *mediapb.TranscodeRequest) (*mediapb.TranscodeResponse, error) {
	data, err := os.ReadFile(f.files.Full(req.Source))
	if err != nil {
		return nil, status.Error(codes.NotFound, err.Error())
	}
	if bytes.Contains(data, []byte(BrokenVideo)) {
		return nil, status.Error(codes.InvalidArgument, "в файле нет видеодорожки")
	}
	f.Transcodes.Add(1)
	base := strings.TrimSuffix(req.Source, filepath.Ext(req.Source))
	name := filepath.Base(base)
	out := &mediapb.TranscodeResponse{Compat: base + ".compat.mp4", Av1: base + ".av1.mp4",
		Hls: strings.TrimSuffix(req.HlsDir, "/") + "/" + name, CompatSize: int64(len(data))}
	for _, rel := range []string{out.Compat, out.Av1, out.Hls + "/master.m3u8"} {
		full := f.files.Full(rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
	}
	return out, nil
}
