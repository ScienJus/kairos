package mcpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/ScienJus/kairos/internal/application"
	"github.com/ScienJus/kairos/internal/domain"
	"github.com/ScienJus/kairos/internal/identity"
)

const artifactChunkBytes = 8 << 10

type readArtifactInput struct {
	ArtifactID string `json:"artifact_id"`
	Offset     int64  `json:"offset,omitempty" jsonschema:"Byte offset, default 0."`
}

type readArtifactOutput struct {
	Encoding   string `json:"encoding"`
	Content    string `json:"content"`
	NextOffset *int64 `json:"next_offset"`
}

func readArtifact(ctx context.Context, service *application.Service, actor identity.Identity, input readArtifactInput) (readArtifactOutput, error) {
	if strings.TrimSpace(input.ArtifactID) == "" {
		return readArtifactOutput{}, errors.New("artifact_id is required")
	}
	if input.Offset < 0 {
		return readArtifactOutput{}, errors.New("offset must be non-negative")
	}
	// Reauthorize every chunk, including continuations after a Claim ends.
	_, file, err := service.OpenArtifact(ctx, domain.ArtifactID(input.ArtifactID), actor)
	if err != nil {
		switch {
		case errors.Is(err, application.ErrForbidden), errors.Is(err, identity.ErrUnauthenticated):
			return readArtifactOutput{}, err
		case errors.Is(err, application.ErrNotFound):
			return readArtifactOutput{}, errors.New("managed Artifact not found")
		default:
			// Store errors may contain private filesystem paths.
			return readArtifactOutput{}, errors.New("cannot open managed Artifact")
		}
	}
	defer file.Close()
	return artifactChunk(file, input.Offset)
}

func artifactChunk(file io.Reader, offset int64) (readArtifactOutput, error) {
	if offset > 0 {
		var err error
		if seeker, ok := file.(io.Seeker); ok {
			_, err = seeker.Seek(offset, io.SeekStart)
		} else {
			_, err = io.CopyN(io.Discard, file, offset)
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return readArtifactOutput{}, errors.New("cannot seek managed Artifact")
		}
	}
	data, err := io.ReadAll(io.LimitReader(file, artifactChunkBytes+1))
	if err != nil {
		return readArtifactOutput{}, errors.New("cannot read managed Artifact")
	}
	if offset > 0 && len(data) == 0 {
		return readArtifactOutput{}, errors.New("offset is past the last byte of the Artifact")
	}
	var out readArtifactOutput
	if len(data) > artifactChunkBytes {
		// Keep a split UTF-8 code point for the next call. Cap the scan for binary data.
		n := artifactChunkBytes
		for n > artifactChunkBytes-(utf8.UTFMax-1) && !utf8.RuneStart(data[n]) {
			n--
		}
		next := offset + int64(n)
		out.NextOffset = &next
		data = data[:n]
	}
	if utf8.Valid(data) && !bytes.ContainsRune(data, 0) {
		out.Encoding, out.Content = "utf-8", string(data)
	} else {
		out.Encoding, out.Content = "base64", base64.StdEncoding.EncodeToString(data)
	}
	return out, nil
}
