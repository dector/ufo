package read

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"

	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/tools"
	"golang.org/x/image/riff"
	"golang.org/x/image/vp8"
	"golang.org/x/image/vp8l"
)

const (
	imageMaxBytes = 4 * 1024 * 1024
	imageMaxSide  = 4096
)

func imageMIME(header []byte) string {
	switch {
	case bytes.HasPrefix(header, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(header, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	case bytes.HasPrefix(header, []byte("GIF87a")), bytes.HasPrefix(header, []byte("GIF89a")):
		return "image/gif"
	case len(header) >= 12 && string(header[:4]) == "RIFF" && string(header[8:12]) == "WEBP":
		return "image/webp"
	default:
		return ""
	}
}

func readImage(ctx context.Context, input io.Reader, mime string) (tools.Result, error) {
	data, err := io.ReadAll(io.LimitReader(input, imageMaxBytes+1))
	if ctxErr := ctx.Err(); ctxErr != nil {
		return tools.Result{}, ctxErr
	}
	if err != nil {
		return tools.Result{}, err
	}
	if len(data) > imageMaxBytes {
		return tools.Result{}, errors.New("image exceeds the 4 MiB Read limit")
	}

	// Inspect headers and frame markers without allocating a decoded pixel buffer.
	var cfg image.Config
	inputBytes := bytes.NewReader(data)
	switch mime {
	case "image/png":
		cfg, err = png.DecodeConfig(inputBytes)
		if err == nil {
			err = checkStillPNG(data[8:])
		}
	case "image/jpeg":
		cfg, err = jpeg.DecodeConfig(inputBytes)
	case "image/gif":
		cfg, err = gif.DecodeConfig(inputBytes)
		if err == nil {
			err = checkStillGIF(data, cfg)
		}
	case "image/webp":
		cfg, err = stillWebPConfig(inputBytes)
	}
	if err != nil {
		return tools.Result{}, fmt.Errorf("cannot attach %s image: %w", mime, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > imageMaxSide || cfg.Height > imageMaxSide {
		return tools.Result{}, fmt.Errorf("image dimensions %dx%d are outside the Read limit of 1–4096 pixels per side", cfg.Width, cfg.Height)
	}
	if err := ctx.Err(); err != nil {
		return tools.Result{}, err
	}
	return tools.Result{Images: []ai.ImageAttachment{{MIMEType: mime, Data: data}}}, nil
}

func checkStillPNG(chunks []byte) error {
	// Each chunk has a four-byte length, four-byte type, payload, and CRC.
	seenData := false
	for len(chunks) >= 12 {
		size := binary.BigEndian.Uint32(chunks[:4])
		if size > uint32(len(chunks)-12) {
			break
		}
		switch string(chunks[4:8]) {
		case "acTL", "fcTL", "fdAT":
			return errors.New("animated PNG (APNG) is not supported")
		case "IDAT":
			seenData = true
		case "IEND":
			if seenData && size == 0 {
				return nil
			}
			return errors.New("invalid PNG image data or IEND chunk")
		}
		chunks = chunks[12+int(size):]
	}
	return errors.New("missing or truncated PNG chunks")
}

func checkStillGIF(data []byte, cfg image.Config) error {
	// Skip the logical screen descriptor and optional global color table.
	if len(data) < 13 {
		return io.ErrUnexpectedEOF
	}
	blocks, ok := skipGIFColorTable(data[13:], data[10])
	if !ok {
		return io.ErrUnexpectedEOF
	}
	seenFrame := false
	for len(blocks) > 0 {
		switch blocks[0] {
		case 0x3b: // Trailer.
			if !seenFrame {
				return errors.New("GIF has no image frame")
			}
			return nil
		case 0x21: // Extension introducer and label.
			if len(blocks) < 2 {
				return io.ErrUnexpectedEOF
			}
			blocks = blocks[2:]
		case 0x2c: // Image descriptor, optional local color table, and LZW code size.
			if seenFrame {
				return errors.New("animated GIF is not supported")
			}
			if len(blocks) < 10 {
				return io.ErrUnexpectedEOF
			}
			left := int(binary.LittleEndian.Uint16(blocks[1:3]))
			top := int(binary.LittleEndian.Uint16(blocks[3:5]))
			width := int(binary.LittleEndian.Uint16(blocks[5:7]))
			height := int(binary.LittleEndian.Uint16(blocks[7:9]))
			if width == 0 || height == 0 || left+width > cfg.Width || top+height > cfg.Height {
				return errors.New("GIF frame exceeds its canvas")
			}
			blocks, ok = skipGIFColorTable(blocks[10:], blocks[9])
			if !ok || len(blocks) < 1 {
				return io.ErrUnexpectedEOF
			}
			blocks = blocks[1:]
			seenFrame = true
		default:
			return errors.New("invalid GIF block")
		}
		// Both extensions and frame data end in a zero-length sub-block.
		for {
			if len(blocks) == 0 || int(blocks[0])+1 > len(blocks) {
				return io.ErrUnexpectedEOF
			}
			size := int(blocks[0])
			blocks = blocks[1+size:]
			if size == 0 {
				break
			}
		}
	}
	return io.ErrUnexpectedEOF
}

func skipGIFColorTable(data []byte, flags byte) ([]byte, bool) {
	if flags&0x80 == 0 {
		return data, true
	}
	size := 3 * (2 << (flags & 7))
	if len(data) < size {
		return nil, false
	}
	return data[size:], true
}

func stillWebPConfig(input io.Reader) (image.Config, error) {
	_, chunks, err := riff.NewReader(input)
	if err != nil {
		return image.Config{}, err
	}
	var cfg image.Config
	var canvas image.Point
	seenImage := false
	for {
		id, size, chunk, err := chunks.Next()
		if err == io.EOF {
			if !seenImage {
				return image.Config{}, errors.New("WebP has no image data")
			}
			if canvas != (image.Point{}) && canvas != image.Pt(cfg.Width, cfg.Height) {
				return image.Config{}, errors.New("WebP image dimensions do not match its canvas")
			}
			return cfg, nil
		}
		if err != nil {
			return image.Config{}, err
		}
		switch string(id[:]) {
		case "ANIM", "ANMF":
			return image.Config{}, errors.New("animated WebP is not supported")
		case "VP8X":
			var header [10]byte
			if size != uint32(len(header)) || canvas != (image.Point{}) {
				return image.Config{}, errors.New("invalid WebP extended header")
			}
			if _, err := io.ReadFull(chunk, header[:]); err != nil {
				return image.Config{}, err
			}
			if header[0]&0x02 != 0 {
				return image.Config{}, errors.New("animated WebP is not supported")
			}
			canvas.X = 1 + (int(header[4]) | int(header[5])<<8 | int(header[6])<<16)
			canvas.Y = 1 + (int(header[7]) | int(header[8])<<8 | int(header[9])<<16)
		case "VP8 ", "VP8L":
			if seenImage {
				return image.Config{}, errors.New("WebP has more than one image chunk")
			}
			seenImage = true
			if id[3] == 'L' {
				cfg, err = vp8l.DecodeConfig(chunk)
			} else {
				decoder := vp8.NewDecoder()
				decoder.Init(chunk, int(size))
				var frame vp8.FrameHeader
				frame, err = decoder.DecodeFrameHeader()
				cfg.Width, cfg.Height = frame.Width, frame.Height
			}
			if err != nil {
				return image.Config{}, err
			}
		}
	}
}
