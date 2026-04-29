// Camelot Forge — Manifest-to-QR encoder/decoder pipeline.
//
// Pipeline:
//
//	Encode: file -> zlib(best) -> ASCII85 -> "!CAMELOT-V1!" prefix -> QR PNG
//	Decode: QR PNG -> strip prefix -> ASCII85 -> zlib inflate -> file
package main

import (
	"bytes"
	"compress/zlib"
	"encoding/ascii85"
	"flag"
	"fmt"
	"image"
	_ "image/png" // register PNG decoder
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	goqr "github.com/skip2/go-qrcode"
)

const (
	payloadPrefix = "!CAMELOT-V1!"

	// QR Version 40 byte-mode capacity ceilings (ISO/IEC 18004).
	qrCapacityLow      = 2953 // L: ~7%  recovery
	qrCapacityMedium   = 2331 // M: ~15% recovery
	qrCapacityQuartile = 1663 // Q: ~25% recovery
	qrCapacityHigh     = 1273 // H: ~30% recovery

	maxManifestBytes = 10 * 1024 * 1024 // 10 MiB sanity cap on input
)

// fatalf prints to stderr and exits with status 1.
func fatalf(format string, args ...interface{}) {
	if !strings.HasSuffix(format, "\n") {
		format += "\n"
	}
	fmt.Fprintf(os.Stderr, format, args...)
	os.Exit(1)
}

// pickErrorLevel returns the highest error-correction level whose capacity
// can hold the given payload, or an error if none can.
func pickErrorLevel(payloadLen int) (goqr.RecoveryLevel, string, error) {
	switch {
	case payloadLen <= qrCapacityHigh:
		return goqr.High, "High (~30%)", nil
	case payloadLen <= qrCapacityQuartile:
		return goqr.Medium, "Medium (~15%)", nil
	case payloadLen <= qrCapacityMedium:
		return goqr.Medium, "Medium (~15%)", nil
	case payloadLen <= qrCapacityLow:
		return goqr.Low, "Low (~7%)", nil
	default:
		return 0, "", fmt.Errorf(
			"payload %d bytes exceeds QR Version 40 capacity (max %d at Low ECC)",
			payloadLen, qrCapacityLow,
		)
	}
}

// validateInput stats the path and enforces the sanity size cap.
func validateInput(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat %q: %w", path, err)
	}
	if info.IsDir() {
		return fmt.Errorf("%q is a directory, expected a file", path)
	}
	if info.Size() == 0 {
		return fmt.Errorf("%q is empty", path)
	}
	if info.Size() > maxManifestBytes {
		return fmt.Errorf("%q is %d bytes; exceeds %d-byte cap", path, info.Size(), maxManifestBytes)
	}
	return nil
}

// encodeManifest reads inputPath, compresses + ASCII85-encodes the contents,
// picks an appropriate error-correction level, and writes a QR PNG to outputPath.
func encodeManifest(inputPath, outputPath string, qrSize int) error {
	if err := validateInput(inputPath); err != nil {
		return err
	}

	data, err := os.ReadFile(inputPath)
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}

	// Zlib best-compression.
	var compressed bytes.Buffer
	zw, err := zlib.NewWriterLevel(&compressed, zlib.BestCompression)
	if err != nil {
		return fmt.Errorf("zlib writer: %w", err)
	}
	if _, err := zw.Write(data); err != nil {
		_ = zw.Close()
		return fmt.Errorf("zlib write: %w", err)
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("zlib close: %w", err)
	}

	// ASCII85 encode via streaming encoder.
	var encoded bytes.Buffer
	enc := ascii85.NewEncoder(&encoded)
	if _, err := enc.Write(compressed.Bytes()); err != nil {
		return fmt.Errorf("ascii85 write: %w", err)
	}
	if err := enc.Close(); err != nil {
		return fmt.Errorf("ascii85 close: %w", err)
	}

	payload := payloadPrefix + encoded.String()

	level, levelName, err := pickErrorLevel(len(payload))
	if err != nil {
		return err
	}

	fmt.Printf("[INFO] Manifest:    %d bytes\n", len(data))
	fmt.Printf("[INFO] Compressed:  %d bytes (%.1f%% of original)\n",
		compressed.Len(), 100*float64(compressed.Len())/float64(len(data)))
	fmt.Printf("[INFO] Payload:     %d bytes\n", len(payload))
	fmt.Printf("[INFO] ECC Level:   %s\n", levelName)

	if err := goqr.WriteFile(payload, level, qrSize, outputPath); err != nil {
		return fmt.Errorf("qr write: %w", err)
	}
	return nil
}

// decodeManifest reads a QR PNG, reverses the pipeline, and writes the
// recovered manifest to outputPath.
func decodeManifest(inputPath, outputPath string) error {
	if err := validateInput(inputPath); err != nil {
		return err
	}

	f, err := os.Open(inputPath)
	if err != nil {
		return fmt.Errorf("open qr: %w", err)
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		return fmt.Errorf("decode image: %w", err)
	}

	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return fmt.Errorf("bitmap: %w", err)
	}
	result, err := qrcode.NewQRCodeReader().Decode(bmp, nil)
	if err != nil {
		return fmt.Errorf("qr decode: %w", err)
	}

	payload := result.GetText()
	if !strings.HasPrefix(payload, payloadPrefix) {
		return fmt.Errorf("missing %q prefix; not a Camelot payload", payloadPrefix)
	}
	body := strings.TrimPrefix(payload, payloadPrefix)

	// ASCII85 -> zlib (both streaming).
	a85 := ascii85.NewDecoder(strings.NewReader(body))
	zr, err := zlib.NewReader(a85)
	if err != nil {
		return fmt.Errorf("zlib reader: %w", err)
	}
	defer zr.Close()

	out, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("create output: %w", err)
	}
	defer out.Close()

	written, err := io.Copy(out, zr)
	if err != nil {
		return fmt.Errorf("inflate: %w", err)
	}

	fmt.Printf("[INFO] Recovered:  %d bytes -> %s\n", written, outputPath)
	return nil
}

func main() {
	var (
		mode    = flag.String("mode", "encode", "mode: encode | decode")
		input   = flag.String("in", "", "input path (manifest for encode, PNG for decode)")
		output  = flag.String("out", "", "output path (PNG for encode, manifest for decode)")
		qrSize  = flag.Int("size", 1024, "QR PNG side length in pixels (encode only)")
		showVer = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()

	if *showVer {
		fmt.Println("camelot-forge v1.0.0")
		return
	}
	if *input == "" {
		fatalf("-in is required (use -h for help)")
	}
	if *output == "" {
		base := strings.TrimSuffix(filepath.Base(*input), filepath.Ext(*input))
		switch *mode {
		case "encode":
			*output = base + ".qr.png"
		case "decode":
			*output = base + ".recovered"
		}
	}

	switch *mode {
	case "encode":
		if err := encodeManifest(*input, *output, *qrSize); err != nil {
			fatalf("encode: %v", err)
		}
		fmt.Printf("--- [SYNC] FORGE COMPLETE -> %s ---\n", *output)
	case "decode":
		if err := decodeManifest(*input, *output); err != nil {
			fatalf("decode: %v", err)
		}
		fmt.Printf("--- [SYNC] RECOVERY COMPLETE -> %s ---\n", *output)
	default:
		fatalf("unknown mode %q (expected encode|decode)", *mode)
	}
}
