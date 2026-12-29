package main

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"
)

const mostRows = 2000

func space(name string) (*object, error) {
	l, err := create("WbemScripting.SWbemLocator")
	if err != nil {
		return nil, err
	}
	defer l.release()
	return l.object("ConnectServer", ".", name)
}

var errEnough = errors.New("enough")

func (windowsComputer) ask(ctx context.Context, name, query string) ([]row, error) {
	return apart(ctx, func() ([]row, error) {
		s, err := space(name)
		if err != nil {
			return nil, err
		}
		defer s.release()
		all := []row{}
		add := func(o *object) error {
			if len(all) == mostRows || ctx.Err() != nil {
				return errEnough
			}
			all = append(all, properties(o, asked(query)))
			return nil
		}
		err = through(s, query, add)
		if len(all) == 0 && strings.HasSuffix(query, " FROM MSFT_StorageReliabilityCounter") {
			// These numbers are read from a disk only when somebody asks for that disk
			err = through(s, "SELECT * FROM MSFT_PhysicalDisk", func(disk *object) error {
				if set, err := disk.object("Associators_", "MSFT_PhysicalDiskToStorageReliabilityCounter"); err == nil {
					defer set.release()
					set.each(add) // a disk that does not answer is left out
				}
				return nil
			})
		}
		if err == errEnough {
			err = nil
		}
		return all, err
	})
}

func through(s *object, query string, f func(*object) error) error {
	const forwardOnlyAtOnce = 0x20 | 0x10
	set, err := s.object("ExecQuery", query, "WQL", forwardOnlyAtOnce)
	if err != nil {
		return err
	}
	defer set.release()
	return set.each(f)
}

// asked finds the names between SELECT and FROM
func asked(query string) []string {
	names, _, _ := strings.Cut(strings.TrimPrefix(query, "SELECT "), " FROM ")
	return strings.Split(names, ", ")
}

func properties(o *object, names []string) row {
	r := row{}
	for _, n := range names {
		v, err := o.get(n)
		if x, ok := v.(*object); ok {
			x.release()
			continue
		}
		if err == nil { // one value that cannot be read is no reason to lose the others
			r[n] = v
		}
	}
	return r
}

func (windowsComputer) tell(ctx context.Context, name, object_, method string, in row) (row, error) {
	return apart(ctx, func() (row, error) {
		s, err := space(name)
		if err != nil {
			return nil, err
		}
		defer s.release()
		o, err := s.object("Get", object_)
		if err != nil {
			return nil, err
		}
		defer o.release()
		arg := []any{method}
		if len(in) > 0 {
			values, err := inValues(o, method)
			if err != nil {
				return nil, err
			}
			defer values.release()
			for k, v := range in {
				if err := values.put(k, v); err != nil {
					return nil, err
				}
			}
			arg = append(arg, values)
		}
		out, err := o.object("ExecMethod_", arg...)
		if err != nil {
			return nil, err
		}
		defer out.release()
		return properties(out, []string{"ReturnValue"}), nil
	})
}

func inValues(o *object, method string) (*object, error) {
	for _, step := range []struct {
		name string
		arg  []any
	}{{"Methods_", nil}, {"Item", []any{method}}, {"InParameters", nil}, {"SpawnInstance_", nil}} {
		next, err := o.object(step.name, step.arg...)
		if step.name != "Methods_" {
			o.release()
		}
		if err != nil {
			return nil, err
		}
		o = next
	}
	return o, nil
}

// The same way leads to Windows Update

func updateSearcher() (session, searcher *object, err error) {
	if session, err = create("Microsoft.Update.Session"); err != nil {
		return
	}
	session.put("ClientApplicationID", "BytesOS helper") // so that the log of Windows says who it was
	if searcher, err = session.object("CreateUpdateSearcher"); err != nil {
		session.release()
	}
	return
}

func number64(o *object, name string) int64 {
	v, _ := o.get(name)
	return row{"": v}.number("")
}

func words(o *object, name string) string {
	v, _ := o.get(name)
	return row{"": v}.text("")
}

func identity(o *object, name string) string {
	i, err := o.object(name)
	if err != nil {
		return ""
	}
	defer i.release()
	return words(i, "UpdateID")
}

func (windowsComputer) history(ctx context.Context) ([]update, error) {
	return apart(ctx, func() ([]update, error) {
		session, s, err := updateSearcher()
		if err != nil {
			return nil, err
		}
		defer session.release()
		defer s.release()
		return readBack(int(number64(s, "GetTotalHistoryCount")), func(from, n int) (all []update, err error) {
			l, err := s.object("QueryHistory", from, n)
			if err != nil {
				return nil, err
			}
			defer l.release()
			for i := range int(number64(l, "Count")) {
				e, err := l.object("Item", i)
				if err != nil {
					return all, err
				}
				if number64(e, "Operation") == 1 { // an installation, not a removal
					when, _ := e.get("Date")
					d, _ := when.(float64)
					all = append(all, update{ID: identity(e, "UpdateIdentity"), Title: words(e, "Title"), When: day(d),
						Result: int(number64(e, "ResultCode")), Code: uint32(number64(e, "HResult"))})
				}
				e.release()
			}
			return all, nil
		})
	})
}

// day: a DATE counts days since the end of 1899, here in world time
func day(d float64) time.Time {
	if d <= 0 || d > 100000 {
		return time.Time{}
	}
	return time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).Add(time.Duration(math.Round(d*86400)) * time.Second)
}

func search(s *object) (*object, error) {
	r, err := s.object("Search", "IsInstalled=0 and IsHidden=0")
	if err != nil {
		return nil, err
	}
	defer r.release()
	return r.object("Updates")
}

func offer(u *object) (o update) {
	o.ID, o.Title = identity(u, "Identity"), words(u, "Title")
	o.MB = int(number64(u, "MaxDownloadSize") >> 20)
	v, err := u.get("EulaAccepted")
	accepted, _ := v.(bool)
	o.Terms = err != nil || !accepted
	if b, err := u.object("InstallationBehavior"); err == nil {
		v, _ := b.get("CanRequestUserInput")
		o.Asks, _ = v.(bool)
		b.release()
	}
	return
}

func (windowsComputer) offered(ctx context.Context) ([]update, error) {
	return apart(ctx, func() ([]update, error) {
		session, s, err := updateSearcher()
		if err != nil {
			return nil, err
		}
		defer session.release()
		defer s.release()
		l, err := search(s)
		if err != nil {
			return nil, err
		}
		defer l.release()
		var all []update
		for i := range int(number64(l, "Count")) {
			u, err := l.object("Item", i)
			if err != nil {
				return all, err
			}
			all = append(all, offer(u))
			u.release()
		}
		return all, nil
	})
}

func (windowsComputer) install(ctx context.Context, id string, heard func(string)) (update, error) {
	return apart(ctx, func() (done update, err error) {
		session, s, err := updateSearcher()
		if err != nil {
			return done, err
		}
		defer session.release()
		defer s.release()
		l, err := search(s)
		if err != nil {
			return done, err
		}
		defer l.release()
		var u *object
		for i := range int(number64(l, "Count")) {
			x, err := l.object("Item", i)
			if err != nil {
				return done, err
			}
			if identity(x, "Identity") == id {
				u = x
				break
			}
			x.release()
		}
		if u == nil {
			return done, errors.New("it is not offered any more")
		}
		defer u.release()
		if done = offer(u); done.Terms || done.Asks { // the plan has said so already, but it may be another one now
			return done, errors.New("it needs its owner")
		}
		one, err := create("Microsoft.Update.UpdateColl")
		if err != nil {
			return done, err
		}
		defer one.release()
		if _, err := one.get("Add", u); err != nil {
			return done, err
		}
		for _, step := range []struct{ say, make, do string }{
			{"loading the update", "CreateUpdateDownloader", "Download"}, {"installing the update", "CreateUpdateInstaller", "Install"}} {
			heard(step.say)
			w, err := session.object(step.make)
			if err != nil {
				return done, err
			}
			defer w.release()
			if err := w.put("Updates", one); err != nil {
				return done, err
			}
			r, err := w.object(step.do)
			if err != nil {
				return done, err
			}
			defer r.release()
			done.Result, done.Code = int(number64(r, "ResultCode")), uint32(number64(r, "HResult"))
			if step.do == "Install" {
				v, _ := r.get("RebootRequired")
				done.Restart, _ = v.(bool)
			}
			if each, err := r.object("GetUpdateResult", 0); err == nil {
				if c := uint32(number64(each, "HResult")); c != 0 {
					done.Code = c
				}
				each.release()
			}
			if done.Result != 2 && done.Result != 3 {
				break
			}
		}
		done.When = time.Now()
		return done, nil
	})
}
