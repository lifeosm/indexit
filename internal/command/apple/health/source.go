package health

import (
	"archive/zip"
	"context"
	_ "embed"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

//go:embed demo.xml
var example string

type document struct {
	scanStore func(context.Context, filters, func(sample) error) error
	open      func() (io.ReadCloser, error)
	file      *os.File
	info      os.FileInfo
}

func (d document) close() {
	if d.file != nil {
		_ = d.file.Close()
	}
}

func (d document) unchanged() error {
	if d.file == nil {
		return nil
	}
	info, err := d.file.Stat()
	if err != nil {
		return err
	}
	if info.Size() != d.info.Size() || !info.ModTime().Equal(d.info.ModTime()) {
		return errors.New("the Health export changed, reopen the snapshot")
	}
	return nil
}

func candidate(name string) bool {
	name = strings.ToLower(path.Base(name))
	return strings.HasSuffix(name, ".xml") && !strings.HasSuffix(name, "_cda.xml") && !strings.HasPrefix(name, ".")
}

func resolve(ctx context.Context, src string, demo bool) (document, error) {
	if demo {
		return document{open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(example)), nil }}, nil
	}
	info, err := os.Stat(src)
	if err != nil {
		return document{}, err
	}
	if info.IsDir() {
		found, err := findXML(ctx, src)
		if err != nil {
			return document{}, err
		}
		return resolve(ctx, found, false)
	}
	if !info.Mode().IsRegular() {
		return document{}, errors.New("expected a regular Health XML or ZIP file")
	}
	f, err := os.Open(src)
	if err != nil {
		return document{}, err
	}
	d := document{file: f}
	d.info, err = f.Stat()
	if err == nil {
		if strings.EqualFold(filepath.Ext(src), ".zip") {
			err = d.selectZIP(ctx)
		} else {
			d.open = func() (io.ReadCloser, error) { return io.NopCloser(io.NewSectionReader(f, 0, d.info.Size())), nil }
		}
	}
	if err != nil {
		d.close()
		return document{}, err
	}
	return d, nil
}

// A localized export may have both a localized wrapper directory and filename.
func findXML(ctx context.Context, src string) (string, error) {
	dirs := []string{src}
	var found string
	for i := 0; i < len(dirs); i++ {
		entries, err := os.ReadDir(dirs[i])
		if err != nil {
			return "", err
		}
		for _, entry := range entries {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			name := filepath.Join(dirs[i], entry.Name())
			if i == 0 && entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") && entry.Name() != "__MACOSX" {
				dirs = append(dirs, name)
			}
			if !entry.Type().IsRegular() || !candidate(entry.Name()) {
				continue
			}
			f, e := os.Open(name)
			if e != nil {
				return "", e
			}
			ok, e := probe(f)
			if e != nil {
				return "", e
			}
			if ok {
				if found != "" {
					return "", errors.New("multiple HealthData documents, specify one XML file")
				}
				found = name
			}
		}
	}
	if found == "" {
		return "", errors.New("no valid HealthData root found here or one directory below, specify the exported XML file")
	}
	return found, nil
}

func (d *document) selectZIP(ctx context.Context) error {
	z, err := zip.NewReader(d.file, d.info.Size())
	if err != nil {
		return fmt.Errorf("open Health ZIP: %w", err)
	}
	for _, entry := range z.File {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !entry.Mode().IsRegular() || !candidate(entry.Name) || strings.HasPrefix(entry.Name, "__MACOSX/") {
			continue
		}
		r, err := entry.Open()
		if err != nil {
			return err
		}
		ok, err := probe(r)
		if err != nil {
			return err
		}
		if ok {
			if d.open != nil {
				return errors.New("multiple HealthData documents in ZIP, specify one XML file")
			}
			d.open = entry.Open
		}
	}
	if d.open == nil {
		return errors.New("no HealthData XML found in ZIP, export all health data on iPhone")
	}
	return nil
}

// Identify localized filenames by the document root. No ZIP member is extracted.
func probe(r io.ReadCloser) (bool, error) {
	defer r.Close()
	dec := xml.NewDecoder(io.LimitReader(r, maxElement))
	// Only UTF-8 Health exports are candidates. Other XML sidecars can declare
	// legacy encodings. Direct file reads still report an unsupported encoding.
	dec.CharsetReader = func(string, io.Reader) (io.Reader, error) { return nil, errRoot }
	_, err := root(dec)
	var syntax *xml.SyntaxError
	if errors.Is(err, errRoot) || errors.Is(err, io.EOF) || errors.As(err, &syntax) {
		return false, nil
	}
	return err == nil, err
}

var errRoot = errors.New("expected a HealthData XML document, not a clinical export")

const maxElement = 8 << 20

func root(dec *xml.Decoder) (xml.Name, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return xml.Name{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local != "HealthData" {
				return xml.Name{}, errRoot
			}
			return t.Name, nil
		case xml.CharData:
			if strings.TrimSpace(strings.TrimPrefix(string(t), "\uFEFF")) != "" {
				return xml.Name{}, errRoot
			}
		}
	}
}

// Reset the byte budget between top-level children, never inside one record.
func (d document) scan(ctx context.Context, f filters, visit func(sample) error) error {
	if d.scanStore != nil {
		return d.scanStore(ctx, f, visit)
	}
	if err := d.unchanged(); err != nil {
		return err
	}
	r, err := d.open()
	if err != nil {
		return err
	}
	defer r.Close()
	lr := &io.LimitedReader{R: r, N: maxElement}
	dec := xml.NewDecoder(lr)
	name, err := root(dec)
	if err != nil {
		return err
	}
	var previous int64
	var ordinal, count int
	ended := false
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		// Replenish only the bytes consumed by the decoder. Read-ahead,
		// including the '<' after whitespace, belongs to the next token.
		offset := dec.InputOffset()
		lr.N += offset - previous
		previous = offset
		tok, err := dec.Token()
		if lr.N == 0 && err != nil {
			return errors.New("an XML element exceeds the 8 MiB limit")
		}
		if errors.Is(err, io.EOF) && ended {
			break
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.EndElement:
			if t.Name != name {
				return errRoot
			}
			ended = true
		case xml.CharData:
			if len(strings.TrimSpace(string(t))) > 0 {
				return errRoot
			}
		case xml.StartElement:
			if ended {
				return errRoot
			}
			switch t.Name.Local {
			case "Record", "Correlation", "Workout", "ActivitySummary":
			default:
				if err = dec.Skip(); err != nil {
					return fmt.Errorf("skip XML element (8 MiB limit): %w", err)
				}
				continue
			}
			ordinal++
			s, err := parse(dec, t, ordinal)
			if err != nil {
				return fmt.Errorf("read Health row h%d (8 MiB limit): %w", ordinal, err)
			}
			if !f.match(s) {
				continue
			}
			if err = visit(s); err != nil {
				return err
			}
			count++
			if f.limit == count || f.id != "" {
				return d.unchanged()
			}
		}
	}
	if f.id != "" && count == 0 {
		return errors.New("no matching Health row for --id in this snapshot")
	}
	return d.unchanged()
}
