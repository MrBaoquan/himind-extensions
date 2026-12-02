package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var acquisitionDigestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func validateAcquisitionDigest(file acquisitionFile) error {
	if !acquisitionDigestPattern.MatchString(file.SHA256) || file.Bytes <= 0 {
		return fmt.Errorf("采集文件校验记录无效")
	}
	return nil
}

func acquisitionStillOwned(db *sql.DB, id, owner string) error {
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM acquisition_jobs WHERE id=? AND lease_owner=? AND lease_until>? AND cancel_requested=0`, id, owner, time.Now().Unix()).Scan(&count)
	if err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("采集已取消或执行租约已失效")
	}
	return nil
}

// Copy into the final directory first, then publish without replacing any file.
// The private staging copy stays available until the entire task is committed.
func commitAcquisitionCopy(ctx context.Context, source, target, digest string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if existing, err := hashFile(target); err == nil {
		if existing == digest {
			return nil
		}
		return fmt.Errorf("目标已有不同内容的文件，请更换目录")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	temporary, err := os.CreateTemp(filepath.Dir(target), ".acquisition-*.tmp")
	if err != nil {
		return err
	}
	name := temporary.Name()
	defer os.Remove(name)
	_, copyErr := io.Copy(temporary, &contextReader{ctx: ctx, reader: input})
	syncErr := temporary.Sync()
	closeErr := temporary.Close()
	if copyErr != nil {
		return copyErr
	}
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	actual, err := hashFile(name)
	if err != nil {
		return err
	}
	if actual != digest {
		return fmt.Errorf("目标文件校验失败")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err = publishAcquisitionFile(name, target); err != nil {
		if existing, readErr := hashFile(target); readErr == nil && existing == digest {
			return nil
		}
		return err
	}
	return nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

func saveAcquisitionFile(ctx context.Context, db *sql.DB, record acquisitionRecord, owner string, file acquisitionFile) (string, error) {
	if err := validateAcquisitionDigest(file); err != nil {
		return "", err
	}
	if err := acquisitionStillOwned(db, record.ID, owner); err != nil {
		return "", err
	}
	destination, err := filepath.Abs(record.Input.DestDir)
	if err != nil {
		return "", err
	}
	filename := safeFilename(filepath.Base(file.Path))
	if filename == "" {
		return "", fmt.Errorf("采集文件名无效")
	}
	target := filepath.Join(destination, filename)
	if existing, err := hashFile(target); err == nil && existing != file.SHA256 {
		ext := filepath.Ext(filename)
		target = filepath.Join(destination, strings.TrimSuffix(filename, ext)+"-"+file.SHA256[:12]+ext)
	}
	if err = commitAcquisitionCopy(ctx, file.Path, target, file.SHA256); err != nil {
		return "", err
	}
	if err = acquisitionStillOwned(db, record.ID, owner); err != nil {
		return "", err
	}
	return target, nil
}

func flushAcquisitionOutbox(db *sql.DB) error {
	rows, err := db.Query(`SELECT event_id,library_id,payload_json FROM acquisition_outbox WHERE delivered=0 ORDER BY created_at`)
	if err != nil {
		return err
	}
	type pending struct{ id, library, payload string }
	var events []pending
	for rows.Next() {
		var event pending
		if err = rows.Scan(&event.id, &event.library, &event.payload); err != nil {
			rows.Close()
			return err
		}
		events = append(events, event)
	}
	readErr := rows.Err()
	rows.Close()
	if readErr != nil {
		return readErr
	}
	for _, event := range events {
		library, err := getLibraryWithDB(db, event.library)
		if err != nil {
			return err
		}
		var decoded catalogEvent
		if err = json.Unmarshal([]byte(event.payload), &decoded); err != nil {
			return err
		}
		// Acquisitions export separate immutable events. Existing user JSONL stays
		// untouched; both formats use the same catalogEvent payload and event_id.
		directory := filepath.Join(library.RootURI, ".himind-media", "catalog", "events")
		path := filepath.Join(directory, event.id+".json")
		if err = publishAcquisitionEvent(path, event.payload); err != nil {
			return err
		}
		if _, err = db.Exec(`UPDATE acquisition_outbox SET delivered=1 WHERE event_id=?`, event.id); err != nil {
			return err
		}
	}
	return nil
}

func publishAcquisitionEvent(path, payload string) error {
	match := func() bool {
		data, err := os.ReadFile(path)
		return err == nil && strings.TrimSpace(string(data)) == payload
	}
	if _, err := os.Lstat(path); err == nil {
		if match() {
			return nil
		}
		return fmt.Errorf("来源记录冲突，需核对后继续")
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".catalog-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := io.WriteString(file, payload+"\n")
	syncErr, closeErr := file.Sync(), file.Close()
	if writeErr != nil {
		return writeErr
	}
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err = publishAcquisitionFile(file.Name(), path); err != nil {
		if match() {
			return nil
		}
		return err
	}
	return nil
}
