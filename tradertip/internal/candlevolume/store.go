package candlevolume

import (
	"bytes"
	"compress/gzip"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"tradertip/internal/durablefile"
	"tradertip/internal/moex"
)

const journalSchema = "sandbox-volume-delta-journal-v1"
const maxDeltaDepth = 32
const maxJournalFrame = 2 * MaxReceiptBytes
const metadataFrameTag byte = 0 // Legacy payloads start with the gzip magic.
const metadataObjectPrefix = "metadata-"

var volumeFrameWriters = sync.Pool{New: func() any {
	writer, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
	return writer
}}

var ErrStoreCapacity = errors.New("volume store capacity reached")

// These are storage budgets, never position/capital or trading limits. A full
// store refuses new observations; it never deletes acknowledged evidence.
type StoreLimits struct {
	MaxBytes   int64
	MaxRecords int64
	CacheBytes int64
}
type StoreStats struct {
	Bytes, Records, CacheBytes int64
	RetainedBytes              int64
	CachedStreams              int
	RecoveredTailBytes         int64
}
type journalHead struct {
	Schema          string
	Offset, Records int64
	Chain           string
}
type candlePatch struct {
	Nil        bool
	Drop, Keep int
	Append     []moex.Candle
}
type storedReceipt struct {
	Schema, ID, BaseID  string
	MetadataID          string `json:"-"`
	BaseOffset          int64
	Depth               int
	ReuseMetadata       bool
	Header              Receipt
	Original, Canonical candlePatch
}
type cachedReceipt struct {
	key, id, metadataID string
	offset              int64
	depth               int
	size                int64
	original, canonical []moex.Candle
}
type Store struct {
	mu                    sync.Mutex
	root                  string
	file                  *os.File
	release               func()
	limits                StoreLimits
	head                  journalHead
	cache                 map[string]*list.Element
	lru                   list.List
	cacheBytes, recovered int64
	usedBytes             int64
	closed, poisoned      bool
	fault                 func(string) error // isolated failure/process-death tests only
}

func storePath(name string) error {
	if name == "" || filepath.Clean(name) != name {
		return fmt.Errorf("volume store path invalid")
	}
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		if strings.HasPrefix(part, ".") || part == "Library" {
			return fmt.Errorf("volume store path restricted")
		}
	}
	abs, err := filepath.Abs(name)
	if err != nil {
		return err
	}
	for p := abs; ; p = filepath.Dir(p) {
		st, e := os.Lstat(p)
		if e != nil && !os.IsNotExist(e) {
			return fmt.Errorf("volume store path unavailable")
		}
		if e == nil && st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("volume store path linked")
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}
func syncStoreDir(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func readStoreRegular(path string, limit int64) ([]byte, error) {
	if err := storePath(path); err != nil {
		return nil, err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > limit {
		return nil, fmt.Errorf("volume store input invalid or too large")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(st, opened) {
		return nil, fmt.Errorf("volume store input changed")
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	after, se := f.Stat()
	if err != nil || se != nil || int64(len(raw)) != opened.Size() || len(raw) > int(limit) || after.Size() != opened.Size() || !after.ModTime().Equal(opened.ModTime()) {
		return nil, fmt.Errorf("volume store input changed during read")
	}
	return raw, nil
}
func retainedStoreBytes(root string) (int64, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0, err
	}
	total := int64(0)
	for _, entry := range entries {
		name := entry.Name()
		metadata, isMetadata := strings.CutPrefix(name, metadataObjectPrefix)
		isMetadata = isMetadata && strings.HasSuffix(metadata, ".json") && identityPattern.MatchString(strings.TrimSuffix(metadata, ".json"))
		if name != "head.json" && name != "receipts.log" && name != "owner.lock" && !isMetadata && !(strings.HasPrefix(name, "uncommitted-") && strings.HasSuffix(name, ".bin")) && !strings.HasPrefix(name, "recovery-pending-") && !strings.HasPrefix(name, ".checkpoint-") {
			return 0, fmt.Errorf("volume store directory contains foreign entries")
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			return 0, fmt.Errorf("volume store entry is not regular")
		}
		if info.Size() > int64(^uint64(0)>>1)-total {
			return 0, fmt.Errorf("volume store byte overflow")
		}
		total += info.Size()
	}
	return total, nil
}
func storeJSON(raw []byte, value any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(value) != nil {
		return fmt.Errorf("volume store record invalid")
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("volume store trailing record")
	}
	canonical, err := json.Marshal(value)
	if err != nil || !bytes.Equal(raw, canonical) {
		return fmt.Errorf("volume store record noncanonical")
	}
	return nil
}

func validateStoreLimits(ctx context.Context, limits StoreLimits) error {
	if ctx == nil || limits.MaxBytes <= 0 || limits.MaxRecords <= 0 || limits.CacheBytes <= 0 || limits.CacheBytes > 256<<20 {
		return fmt.Errorf("explicit bounded volume storage configuration required")
	}
	return ctx.Err()
}

func OpenStore(ctx context.Context, root string, limits StoreLimits) (store *Store, cause error) {
	if err := validateStoreLimits(ctx, limits); err != nil {
		return nil, err
	}
	if err := storePath(root); err != nil {
		return nil, err
	}
	// Refuse an unrelated existing directory before creating even lock/head
	// files. A rejected configuration must not seed journals in foreign state.
	if existing, err := os.Lstat(root); err == nil {
		if !existing.IsDir() {
			return nil, fmt.Errorf("volume store root is not a directory")
		}
		used, err := retainedStoreBytes(root)
		if err != nil || used > limits.MaxBytes {
			return nil, fmt.Errorf("volume store layout or retained budget invalid")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	if err := storePath(root); err != nil {
		return nil, err
	}
	if err := syncStoreDir(filepath.Dir(root)); err != nil {
		return nil, err
	}
	release, err := lockStore(root)
	if err != nil {
		return nil, err
	}
	s := &Store{root: root, release: release, limits: limits, cache: map[string]*list.Element{}}
	defer func() {
		if cause != nil {
			s.Close()
		}
	}()
	for _, n := range []string{"receipts.log", "head.json"} {
		if err := storePath(filepath.Join(root, n)); err != nil {
			return nil, err
		}
	}
	s.file, err = os.OpenFile(filepath.Join(root, "receipts.log"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	st, err := s.file.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, fmt.Errorf("volume journal not regular")
	}
	raw, err := readStoreRegular(filepath.Join(root, "head.json"), 4096)
	if os.IsNotExist(err) {
		if st.Size() != 0 {
			return nil, fmt.Errorf("volume journal committed head missing")
		}
		s.head = journalHead{Schema: journalSchema, Chain: strings.Repeat("0", 64)}
		if err = s.file.Sync(); err != nil {
			return nil, err
		}
		if err = s.writeHead(s.head); err != nil {
			return nil, err
		}
	} else if err != nil || len(raw) > 4096 || storeJSON(raw, &s.head) != nil {
		return nil, fmt.Errorf("volume journal head invalid")
	}
	if s.head.Schema != journalSchema || s.head.Offset < 0 || s.head.Records < 0 || !identityPattern.MatchString(s.head.Chain) || s.head.Offset > limits.MaxBytes || s.head.Records > limits.MaxRecords || st.Size() < s.head.Offset {
		return nil, fmt.Errorf("volume journal head/size/budget mismatch")
	}
	chain := strings.Repeat("0", 64)
	count := int64(0)
	verifiedMetadata := make(map[string]struct{})
	for offset := int64(0); offset < s.head.Offset; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		payload, next, e := readStoreFrame(s.file, offset, s.head.Offset)
		if e != nil {
			return nil, e
		}
		metadataID, _, e := splitStoredPayload(payload)
		if e != nil {
			return nil, e
		}
		if _, verified := verifiedMetadata[metadataID]; metadataID != "" && !verified {
			if _, _, e := s.readMetadata(metadataID); e != nil {
				return nil, e
			}
			verifiedMetadata[metadataID] = struct{}{}
		}
		chain = frameChain(chain, payload)
		count++
		offset = next
	}
	if chain != s.head.Chain || count != s.head.Records {
		return nil, fmt.Errorf("volume journal committed chain mismatch")
	}
	s.usedBytes, err = retainedStoreBytes(root)
	if err != nil || s.usedBytes > limits.MaxBytes {
		return nil, fmt.Errorf("volume store retained bytes exceed budget or layout invalid")
	}
	if st.Size() > s.head.Offset {
		if st.Size()-s.head.Offset > maxJournalFrame+36 {
			return nil, fmt.Errorf("volume journal excess uncommitted tail")
		}
		tail := make([]byte, st.Size()-s.head.Offset)
		if _, err = s.file.ReadAt(tail, s.head.Offset); err != nil {
			return nil, err
		}
		if err = s.keepRecoveryTail(tail); err != nil {
			return nil, err
		}
		if err = s.file.Truncate(s.head.Offset); err != nil {
			return nil, err
		}
		if err = s.file.Sync(); err != nil {
			return nil, err
		}
		s.recovered = int64(len(tail))
		s.usedBytes, err = retainedStoreBytes(root)
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}
func (s *Store) writeHead(h journalHead) error {
	path := filepath.Join(s.root, "head.json")
	if err := storePath(path); err != nil {
		return err
	}
	raw, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return durablefile.Write(path, raw, 0600)
}
func (s *Store) keepRecoveryTail(raw []byte) error {
	path := filepath.Join(s.root, "uncommitted-"+hash(raw)+".bin")
	if err := storePath(path); err != nil {
		return err
	}
	if old, err := readStoreRegular(path, int64(len(raw))); err == nil {
		if !bytes.Equal(old, raw) {
			return fmt.Errorf("volume recovery evidence conflicts")
		}
		return syncStoreDir(s.root)
	} else if !os.IsNotExist(err) {
		return err
	}
	if int64(len(raw)) > s.limits.MaxBytes-s.usedBytes {
		return fmt.Errorf("volume recovery copy exceeds retained-byte budget")
	}
	return s.publishObject(path, raw)
}

func (s *Store) publishObject(path string, raw []byte) error {
	f, err := os.CreateTemp(s.root, "recovery-pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = f.Chmod(0600); err != nil {
		return err
	}
	if n, e := f.Write(raw); e != nil || n != len(raw) {
		return fmt.Errorf("volume store object write incomplete")
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Link(f.Name(), path); err != nil {
		return err
	}
	if err = os.Remove(f.Name()); err != nil {
		return err
	}
	return syncStoreDir(s.root)
}

func (s *Store) metadataPath(id string) string {
	return filepath.Join(s.root, metadataObjectPrefix+id+".json")
}

func (s *Store) readMetadata(id string) ([]json.RawMessage, int64, error) {
	raw, err := readStoreRegular(s.metadataPath(id), MaxReceiptBytes)
	if err != nil {
		return nil, 0, fmt.Errorf("volume receipt metadata %s unavailable: %w", id, err)
	}
	var metadata []json.RawMessage
	if hash(raw) != id || storeJSON(raw, &metadata) != nil || len(metadata) == 0 {
		return nil, 0, fmt.Errorf("volume receipt metadata identity or encoding differs")
	}
	return metadata, int64(len(raw)), nil
}

func frameChain(previous string, payload []byte) string {
	prior, _ := hex.DecodeString(previous)
	digest := sha256.Sum256(payload)
	return hash(append(prior, digest[:]...))
}
func readStoreFrame(file *os.File, offset, limit int64) ([]byte, int64, error) {
	var length [4]byte
	if offset < 0 || offset > limit-36 {
		return nil, offset, fmt.Errorf("volume journal frame truncated")
	}
	if _, err := file.ReadAt(length[:], offset); err != nil {
		return nil, offset, err
	}
	n := int64(binary.BigEndian.Uint32(length[:]))
	if n <= 0 || n > maxJournalFrame || n > limit-offset-36 {
		return nil, offset, fmt.Errorf("volume journal frame length invalid")
	}
	raw := make([]byte, n+32)
	if _, err := file.ReadAt(raw, offset+4); err != nil {
		return nil, offset, err
	}
	digest := sha256.Sum256(raw[:n])
	if !bytes.Equal(digest[:], raw[n:]) {
		return nil, offset, fmt.Errorf("volume journal frame checksum differs")
	}
	return raw[:n], offset + 36 + n, nil
}
func receiptKey(r Receipt) string {
	return fmt.Sprintf("%s/%d/%s/%s", r.Ticker, r.IntervalMinutes, r.CodeID, r.PolicyID)
}
func makePatch(base, next []moex.Candle) candlePatch {
	if next == nil {
		return candlePatch{Nil: true}
	}
	p := candlePatch{Append: next}
	if len(base) == 0 || len(next) == 0 {
		return p
	}
	drop := 0
	for drop < len(base) && base[drop].Begin.Before(next[0].Begin) {
		drop++
	}
	keep := 0
	for drop+keep < len(base) && keep < len(next) && base[drop+keep] == next[keep] {
		keep++
	}
	p.Drop, p.Keep, p.Append = drop, keep, next[keep:]
	return p
}
func applyPatch(base []moex.Candle, p candlePatch) ([]moex.Candle, error) {
	if p.Nil {
		if p.Drop != 0 || p.Keep != 0 || len(p.Append) != 0 {
			return nil, fmt.Errorf("invalid nil candle patch")
		}
		return nil, nil
	}
	if p.Drop < 0 || p.Keep < 0 || p.Drop > len(base) || p.Keep > len(base)-p.Drop || p.Keep > maxRows-len(p.Append) {
		return nil, fmt.Errorf("invalid bounded candle patch")
	}
	out := make([]moex.Candle, 0, p.Keep+len(p.Append))
	out = append(out, base[p.Drop:p.Drop+p.Keep]...)
	out = append(out, p.Append...)
	return out, nil
}
func encodeStored(r storedReceipt) ([]byte, error) {
	raw, err := json.Marshal(r)
	if err != nil || len(raw) > maxJournalFrame {
		return nil, fmt.Errorf("volume journal encoding budget")
	}
	var out bytes.Buffer
	if r.MetadataID != "" {
		digest, err := hex.DecodeString(r.MetadataID)
		if err != nil || len(digest) != sha256.Size {
			return nil, fmt.Errorf("volume metadata reference invalid")
		}
		out.WriteByte(metadataFrameTag)
		out.Write(digest)
	}
	writer := volumeFrameWriters.Get().(*gzip.Writer)
	writer.Reset(&out)
	defer func() {
		writer.Reset(io.Discard)
		volumeFrameWriters.Put(writer)
	}()
	if _, err = writer.Write(raw); err != nil {
		return nil, err
	}
	if err = writer.Close(); err != nil {
		return nil, err
	}
	if out.Len() > maxJournalFrame {
		return nil, fmt.Errorf("volume journal compressed budget")
	}
	return out.Bytes(), nil
}

func splitStoredPayload(payload []byte) (string, []byte, error) {
	var id string
	if len(payload) > 0 && payload[0] == metadataFrameTag {
		const header = 1 + sha256.Size
		if len(payload) < header {
			return "", nil, fmt.Errorf("volume metadata reference truncated")
		}
		id, payload = hex.EncodeToString(payload[1:header]), payload[header:]
	}
	if len(payload) < 2 || payload[0] != 0x1f || payload[1] != 0x8b {
		return "", nil, fmt.Errorf("volume journal payload encoding invalid")
	}
	return id, payload, nil
}

func decodeStored(payload []byte) (storedReceipt, error) {
	var r storedReceipt
	id, payload, err := splitStoredPayload(payload)
	if err != nil {
		return r, err
	}
	reader, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return r, err
	}
	defer reader.Close()
	raw, err := io.ReadAll(io.LimitReader(reader, maxJournalFrame+1))
	if err != nil || len(raw) > maxJournalFrame || storeJSON(raw, &r) != nil || r.Schema != journalSchema || !identityPattern.MatchString(r.ID) || r.Depth < 0 || r.Depth > maxDeltaDepth {
		return r, fmt.Errorf("volume delta record invalid")
	}
	if id != "" && (r.ReuseMetadata || r.Header.Metadata != nil) {
		return r, fmt.Errorf("volume delta record has conflicting metadata")
	}
	r.MetadataID = id
	return r, nil
}
func validStoredReceipt(r Receipt) bool {
	return r.Schema == Schema && r.Environment == "SANDBOX" && identityPattern.MatchString(r.CodeID) && identityPattern.MatchString(r.PolicyID) && tickerPattern.MatchString(r.Ticker) && r.IntervalMinutes > 0 && r.IntervalMinutes <= 1440 &&
		(r.Status == "NORMALIZED" || r.Status == "REJECTED" || r.Status == "EMPTY") && !r.SourceIndependentlyAttested && !r.EconomicsValidated && !r.ExecutionAuthorized && !r.LiveAuthorized
}

// A maintenance tool must not rotate/append the active journal behind this
// writer. Never acknowledge data written to an unlinked old inode or replace
// an unexpected committed pointer with the in-memory copy.
func (s *Store) checkActive(expectedSize int64) error {
	path := filepath.Join(s.root, "receipts.log")
	if err := storePath(path); err != nil {
		return err
	}
	named, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("volume journal pathname unavailable")
	}
	opened, err := s.file.Stat()
	if err != nil || !named.Mode().IsRegular() || !os.SameFile(named, opened) || opened.Size() != expectedSize {
		return fmt.Errorf("active volume journal changed")
	}
	raw, err := readStoreRegular(filepath.Join(s.root, "head.json"), 4096)
	expected, _ := json.Marshal(s.head)
	if err != nil || !bytes.Equal(raw, expected) {
		return fmt.Errorf("active volume journal head changed")
	}
	return nil
}

func (s *Store) Record(ctx context.Context, raw []byte) (string, error) {
	if s == nil {
		return "", fmt.Errorf("volume store unavailable")
	}
	r, err := parseStoreReceipt(ctx, raw)
	if err != nil {
		return "", err
	}
	return s.recordReceipt(ctx, raw, r)
}

func parseStoreReceipt(ctx context.Context, raw []byte) (Receipt, error) {
	var r Receipt
	if ctx == nil || len(raw) > MaxReceiptBytes {
		return r, fmt.Errorf("bounded volume receipt required")
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if storeJSON(raw, &r) != nil || !validStoredReceipt(r) {
		return r, fmt.Errorf("volume receipt contract invalid")
	}
	return r, nil
}

func (s *Store) recordReceipt(ctx context.Context, raw []byte, r Receipt) (string, error) {
	id := hash(raw)
	key := receiptKey(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.poisoned {
		return "", fmt.Errorf("volume store unavailable or requires recovery")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := s.checkActive(s.head.Offset); err != nil {
		s.poisoned = true
		return "", err
	}
	var base *cachedReceipt
	if element := s.cache[key]; element != nil {
		base = element.Value.(*cachedReceipt)
		s.lru.MoveToFront(element)
	}
	if base != nil {
		if _, _, err := readStoreFrame(s.file, base.offset, s.head.Offset); err != nil {
			s.poisoned = true
			return "", err
		}
	}
	doc := storedReceipt{Schema: journalSchema, ID: id, BaseOffset: -1, Header: r}
	doc.Header.Original, doc.Header.Canonical = nil, nil
	cacheSize := int64(len(raw)) + 1024
	var newMetadata []byte
	if len(r.Metadata) > 0 {
		metadata, err := json.Marshal(r.Metadata)
		if err != nil {
			return "", err
		}
		doc.MetadataID = hash(metadata)
		doc.Header.Metadata = nil
		cacheSize -= int64(len(metadata))
		old, err := readStoreRegular(s.metadataPath(doc.MetadataID), int64(len(metadata)))
		switch {
		case err == nil && bytes.Equal(old, metadata):
		case os.IsNotExist(err) && (base == nil || base.metadataID != doc.MetadataID):
			newMetadata = metadata
		default:
			s.poisoned = true
			return "", fmt.Errorf("volume receipt metadata unavailable or differs: %s", doc.MetadataID)
		}
	}
	if base != nil && base.id == id {
		return id, nil
	}
	if s.head.Records >= s.limits.MaxRecords {
		return "", ErrStoreCapacity
	}
	// Every new delta chain uses a single metadata object. A change in the
	// source snapshots starts a literal frame with its own evidence.
	if base != nil && base.metadataID == doc.MetadataID && base.depth < maxDeltaDepth {
		doc.BaseOffset, doc.BaseID, doc.Depth = base.offset, base.id, base.depth+1
		doc.Original, doc.Canonical = makePatch(base.original, r.Original), makePatch(base.canonical, r.Canonical)
	} else {
		doc.Original, doc.Canonical = makePatch(nil, r.Original), makePatch(nil, r.Canonical)
	}
	payload, err := encodeStored(doc)
	if err != nil {
		return "", err
	}
	frameBytes := int64(len(payload) + 36)
	objectBytes := int64(len(newMetadata))
	// Leave space for a temporary object name or a retained recovery frame.
	needed := objectBytes + max(objectBytes, 2*frameBytes+4096)
	if needed > s.limits.MaxBytes-s.usedBytes {
		return "", ErrStoreCapacity
	}
	if s.fault != nil {
		if err = s.fault("before-frame"); err != nil {
			return "", err
		}
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if newMetadata != nil {
		if err = s.publishObject(s.metadataPath(doc.MetadataID), newMetadata); err != nil {
			s.poisoned = true
			return "", err
		}
		s.usedBytes += objectBytes
		if s.fault != nil {
			if err = s.fault("after-metadata"); err != nil {
				return "", err
			}
		}
		if err = ctx.Err(); err != nil {
			return "", err
		}
	}
	frame := make([]byte, 4+len(payload)+32)
	binary.BigEndian.PutUint32(frame, uint32(len(payload)))
	copy(frame[4:], payload)
	digest := sha256.Sum256(payload)
	copy(frame[4+len(payload):], digest[:])
	n, err := s.file.WriteAt(frame, s.head.Offset)
	if err != nil || n != len(frame) {
		s.poisoned = true
		return "", fmt.Errorf("volume journal write incomplete")
	}
	if err = s.file.Sync(); err != nil {
		s.poisoned = true
		return "", err
	}
	if err = s.checkActive(s.head.Offset + int64(len(frame))); err != nil {
		s.poisoned = true
		return "", err
	}
	if s.fault != nil {
		if err = s.fault("before-head"); err != nil {
			s.poisoned = true
			return "", err
		}
	}
	// Once the frame is durable, finish committing the observation even if
	// the caller's quote deadline expires. The cancelled caller still gets
	// no receipt, and later quotes can append to a consistent journal.
	head := journalHead{Schema: journalSchema, Offset: s.head.Offset + int64(len(frame)), Records: s.head.Records + 1, Chain: frameChain(s.head.Chain, payload)}
	if err = s.writeHead(head); err != nil {
		s.poisoned = true
		return "", err
	}
	offset := s.head.Offset
	s.head = head
	s.usedBytes, err = retainedStoreBytes(s.root)
	if err != nil {
		s.poisoned = true
		return "", err
	}
	if old := s.cache[key]; old != nil {
		s.cacheBytes -= old.Value.(*cachedReceipt).size
		s.lru.Remove(old)
		delete(s.cache, key)
	}
	if cacheSize <= s.limits.CacheBytes {
		entry := &cachedReceipt{key: key, id: id, metadataID: doc.MetadataID, offset: offset, depth: doc.Depth, size: cacheSize, original: r.Original, canonical: r.Canonical}
		s.cache[key] = s.lru.PushFront(entry)
		s.cacheBytes += entry.size
		for s.cacheBytes > s.limits.CacheBytes || len(s.cache) > 1024 {
			last := s.lru.Back()
			entry := last.Value.(*cachedReceipt)
			s.cacheBytes -= entry.size
			delete(s.cache, entry.key)
			s.lru.Remove(last)
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return id, nil
}

type restoredReceipt struct {
	receipt        Receipt
	id, metadataID string
}

func (s *Store) restore(ctx context.Context, offset, limit int64, depth int, budget *int64) (restoredReceipt, error) {
	var none restoredReceipt
	if err := ctx.Err(); err != nil {
		return none, err
	}
	if depth > maxDeltaDepth {
		return none, fmt.Errorf("volume replay depth exceeded")
	}
	payload, _, err := readStoreFrame(s.file, offset, limit)
	if err != nil {
		return none, err
	}
	doc, err := decodeStored(payload)
	if err != nil {
		return none, err
	}
	encoded, _ := json.Marshal(doc)
	*budget -= int64(len(encoded))
	if *budget < 0 {
		return none, fmt.Errorf("volume replay byte budget exceeded")
	}
	var base restoredReceipt
	if doc.BaseOffset >= 0 {
		if doc.BaseOffset >= offset || doc.Depth == 0 {
			return none, fmt.Errorf("volume delta cycle or depth invalid")
		}
		base, err = s.restore(ctx, doc.BaseOffset, limit, depth+1, budget)
		if err != nil {
			return none, err
		}
		if base.id != doc.BaseID || receiptKey(base.receipt) != receiptKey(doc.Header) {
			return none, fmt.Errorf("volume delta base differs")
		}
	} else if doc.BaseID != "" || doc.Depth != 0 || doc.ReuseMetadata {
		return none, fmt.Errorf("volume literal base invalid")
	}
	r := doc.Header
	switch {
	case doc.ReuseMetadata, doc.MetadataID != "" && doc.MetadataID == base.metadataID:
		r.Metadata = base.receipt.Metadata
	case doc.MetadataID != "":
		var size int64
		r.Metadata, size, err = s.readMetadata(doc.MetadataID)
		if err != nil {
			return none, err
		}
		*budget -= size
		if *budget < 0 {
			return none, fmt.Errorf("volume replay byte budget exceeded")
		}
	}
	r.Original, err = applyPatch(base.receipt.Original, doc.Original)
	if err != nil {
		return none, err
	}
	r.Canonical, err = applyPatch(base.receipt.Canonical, doc.Canonical)
	if err != nil {
		return none, err
	}
	raw, err := json.Marshal(r)
	if err != nil || len(raw) > MaxReceiptBytes || hash(raw) != doc.ID || !validStoredReceipt(r) {
		return none, fmt.Errorf("restored volume receipt identity differs")
	}
	return restoredReceipt{receipt: r, id: doc.ID, metadataID: doc.MetadataID}, nil
}

// Read scans the bounded committed journal for offline inspection. Runtime
// consumers receive their exact ID directly from Record/ReadBatch, not here.
func (s *Store) Read(ctx context.Context, id string) ([]byte, error) {
	if s == nil || ctx == nil || !identityPattern.MatchString(id) {
		return nil, fmt.Errorf("volume receipt lookup invalid")
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, fmt.Errorf("volume store closed")
	}
	limit := s.head.Offset
	s.mu.Unlock()
	for offset := int64(0); offset < limit; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		payload, next, err := readStoreFrame(s.file, offset, limit)
		if err != nil {
			return nil, err
		}
		doc, err := decodeStored(payload)
		if err != nil {
			return nil, err
		}
		if doc.ID == id {
			budget := int64(maxJournalFrame)
			r, err := s.restore(ctx, offset, limit, 0, &budget)
			if err != nil {
				return nil, err
			}
			return json.Marshal(r.receipt)
		}
		offset = next
	}
	return nil, fmt.Errorf("volume receipt not found")
}
func (s *Store) Stats() StoreStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return StoreStats{Bytes: s.head.Offset, Records: s.head.Records, CacheBytes: s.cacheBytes, RetainedBytes: s.usedBytes, CachedStreams: len(s.cache), RecoveredTailBytes: s.recovered}
}
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	var err error
	if s.file != nil {
		err = s.file.Close()
	}
	if s.release != nil {
		s.release()
	}
	return err
}
