package std

import (
	"archive/zip"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash/crc32"
	"io"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const zipContentTotalBytes = 4 << 20

func registerZIPContentManifest(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "archive.zip_content_manifest", Version: "1.0.0",
			Inputs: al.Ports{"data": al.String}, Output: al.Records, Effect: al.Pure},
		Apply: zipContentManifest,
	})
}

// zipContentManifest hashes decompressed regular member bytes, not the
// archive serialization, central-directory metadata or base64 text.
// It refuses partial coverage and never extracts any archive member.
func zipContentManifest(ctx context.Context, in al.Inputs) (any, error) {
	z, err := zipOpen(ctx, in["data"].(string))
	if err != nil {
		return nil, err
	}
	// Validate every declared member and the cumulative size before any
	// decompression. Directory entries have a narrow zero-store profile.
	var declared uint64
	for _, f := range z.File {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		switch zipKind(f) {
		case "directory":
			if f.Method != zip.Store || f.CompressedSize64 != 0 || f.UncompressedSize64 != 0 || f.CRC32 != 0 {
				return nil, al.Reject(al.Invalid)
			}
		case "file":
			if f.UncompressedSize64 > zipMaxMember || f.UncompressedSize64 > zipContentTotalBytes-declared {
				return nil, al.Reject(al.Limit)
			}
			declared += f.UncompressedSize64
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	files := slices.Clone(z.File)
	slices.SortFunc(files, func(a, b *zip.File) int { return cmp.Compare(a.Name, b.Name) })
	out := make([]any, 0, len(files))
	var verifiedTotal int64
	outputBytes := 2
	for _, f := range files {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := al.Inputs{"path": f.Name, "kind": zipKind(f), "bytes": int64(0), "sha256": nil}
		if zipKind(f) == "file" {
			limit := min(int64(zipMaxMember), int64(zipContentTotalBytes)-verifiedTotal)
			r, err := f.Open()
			if err != nil {
				return nil, al.Reject(al.Invalid)
			}
			sha, crc := sha256.New(), crc32.NewIEEE()
			n, readErr := io.Copy(io.MultiWriter(sha, crc), io.LimitReader(zipContextReader{ctx, r}, limit+1))
			closeErr := r.Close()
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if n > limit {
				return nil, al.Reject(al.Limit)
			}
			// Explicit CRC and size comparison includes declared zeros.
			if readErr != nil || closeErr != nil || uint64(n) != f.UncompressedSize64 || crc.Sum32() != f.CRC32 {
				return nil, al.Reject(al.Invalid)
			}
			verifiedTotal += n
			row["bytes"] = n
			row["sha256"] = hex.EncodeToString(sha.Sum(nil))
		}
		raw, err := json.Marshal(row)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		outputBytes += len(raw)
		if len(out) > 0 {
			outputBytes++
		}
		if outputBytes > zipMaxListing {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
