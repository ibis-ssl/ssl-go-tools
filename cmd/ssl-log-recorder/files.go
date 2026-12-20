package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/RoboCup-SSL/ssl-go-tools/pkg/persistence"
)

type recording struct {
	stem     string
	official *persistence.Writer
	feedback *os.File
}

// All sessions, including official-only sessions, first reserve the same name
// exclusively. No other file is opened for appending or truncation.
func reserve(dir string, start time.Time, withFeedback bool) (*recording, error) {
	base := filepath.Join(dir, start.Format("2006-01-02_15-04-05"))
	for i := 0; ; i++ {
		stem := base
		if i > 0 {
			stem = fmt.Sprintf("%s-%d", base, i)
		}
		path := stem + ".log.gz.partial"
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		cleanup := func() error { return errors.Join(f.Close(), os.Remove(path)) }
		used := false
		for _, suffix := range []string{".log", ".log.gz", ".feedback", ".feedback.partial", ".log.partial", ".partial"} {
			_, err = os.Lstat(stem + suffix)
			if err == nil {
				used = true
				break
			}
			if !os.IsNotExist(err) {
				return nil, errors.Join(err, cleanup())
			}
		}
		if used {
			if err := cleanup(); err != nil {
				return nil, err
			}
			continue
		}
		r := &recording{stem: stem}
		if withFeedback {
			r.feedback, err = os.OpenFile(stem+".feedback.partial", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				if e := cleanup(); e != nil {
					return nil, errors.Join(e, err)
				}
				if os.IsExist(err) {
					continue
				}
				return nil, err
			}
			if err := feedbackHeader(r.feedback); err != nil {
				return nil, errors.Join(err, r.feedback.Close(), cleanup())
			}
		}
		r.official, err = persistence.NewGzipWriter(f)
		if err != nil {
			if r.feedback != nil {
				err = errors.Join(err, r.feedback.Close())
			}
			return nil, errors.Join(err, cleanup())
		}
		return r, nil
	}
}

// Publish atomically without replacing an unrelated final file.
func publish(name string) error {
	if err := os.Link(name+".partial", name); err != nil {
		return err
	}
	return os.Remove(name + ".partial")
}

// Called after receivers drain. Failure of the optional sidecar must not undo
// a completed official recording.
func (r *recording) finish(officialErr, feedbackErr error) error {
	officialErr = errors.Join(officialErr, r.official.Close())
	if officialErr == nil {
		officialErr = publish(r.stem + ".log.gz")
	}
	if r.feedback != nil {
		if officialErr == nil && feedbackErr == nil {
			feedbackErr = feedbackEnd(r.feedback)
		}
		feedbackErr = errors.Join(feedbackErr, r.feedback.Close())
		if officialErr == nil && feedbackErr == nil {
			feedbackErr = publish(r.stem + ".feedback")
		}
	}
	return errors.Join(officialErr, feedbackErr)
}
