package windows

import (
	"cmp"
	"errors"
	"path"
	"slices"
	"strings"
	"time"
)

// Why a file cannot be saved, in words for its owner
var (
	ErrOnline = errors.New("it was only online, on this disk is nothing but its name")
	ErrLocked = errors.New("Windows has encrypted it, and only its user can open it there")
	errPart   = errors.New("a part of this folder is damaged, so some of its files are missing here")
	errLeft   = errors.New("it belongs to Windows or to a program")
)

// Own is one file that somebody has made or kept
type Own struct {
	Path    string // like "Users/Ann/Desktop/letter.txt"
	Changed time.Time
	Content *Stream
	Why     error // then there is no content. errLeft: nothing is wrong, it only does not count
}

// What Windows and its programs need for themselves. All of that comes back with a new
// installation, and nobody has put a letter or a picture there.
var (
	notTop  = []string{"Program Files", "Program Files (x86)", "Program Files (Arm)", "WindowsApps", "Recovery", "MSOCache", "Config.Msi", "System Volume Information", "$Recycle.Bin", "Recycler", "$WINDOWS.~BT", "$WINDOWS.~WS", "$Windows.~LS", "$WINDOWS.~Q", "$INPLACE.~TR", "$UPGRADE.~OS", "$SysReset", "$WinREAgent", "$GetCurrent"}
	notSys  = []string{"Windows", "ProgramData", "PerfLogs", "Boot", "EFI", "Intel", "AMD", "NVIDIA", "Windows.old", "Windows.old.000", "ESD", "OneDriveTemp"} // only where there is a Windows
	people  = []string{"Users", "Documents and Settings"}                                                                                                      // these come first, and one by one
	notUser = []string{"Default", "Default User"}
	forAll  = []string{"Public", "All Users"} // until Windows XP "Shared Documents" are in the second one. Later it is only another name
	notHome = []string{"AppData", "Application Data", "Local Settings", "Cookies", "NetHood", "PrintHood", "Recent", "SendTo", "Start Menu", "Templates", "IntelGraphicsProfiles", "MicrosoftEdgeBackups"}
	// The usual places of letters inside of what belongs to programs. Beside them lie passwords,
	// so nothing else is taken there.
	mail = []string{"AppData/Local/Microsoft/Outlook", "AppData/Local/Microsoft/Windows Live Mail", "AppData/Local/Microsoft/Windows Mail", "AppData/Roaming/Thunderbird/Profiles/*/Mail", "AppData/Roaming/Thunderbird/Profiles/*/ImapMail",
		"Local Settings/Application Data/Microsoft/Outlook", "Local Settings/Application Data/Identities", "Application Data/Thunderbird/Profiles/*/Mail", "Application Data/Thunderbird/Profiles/*/ImapMail"}
	first = []string{"Desktop", "Documents", "My Documents", "Pictures", "OneDrive", "Videos", "Music", "Favorites", "Downloads"}
)

func among(all []string, name string) int {
	return slices.IndexFunc(all, func(n string) bool { return strings.EqualFold(n, name) })
}

const (
	mostFolders = 200000
	deepest     = 100 // folders in each other
)

// Owned hands over all that belongs to the people of this computer and not to Windows.
// The most important folders come first, because a dying disk may not last to the end.
// It ends early only if on gives an error back.
func (d *Disk) Owned(on func(Own) error) error {
	known, told := map[int64]bool{}, map[int64]bool{}
	bad := func(e Entry, at string, why error) error { // each folder is told once
		if told[number(e.ref)] {
			return nil
		}
		told[number(e.ref)] = true
		return on(Own{Path: at, Changed: e.Changed, Why: why})
	}
	var walk func(e Entry, at string, not, before []string) error
	walk = func(e Entry, at string, not, before []string) error {
		if known[number(e.ref)] {
			return nil
		}
		if known[number(e.ref)] = true; len(known) > mostFolders || strings.Count(at, "/") > deepest {
			return on(Own{Path: at, Changed: e.Changed, Why: errEndless})
		}
		all, err := d.names(e.ref)
		if err != nil {
			return bad(e, at, err)
		}
		if d.hurt[e.ref] {
			if err := bad(e, at+"/", errPart); err != nil {
				return err
			}
		}
		place := func(e Entry) int { // files between the first folders and the others
			if i := among(before, e.Name); i >= 0 {
				return i - len(before)
			} else if e.Folder {
				return 1
			}
			return 0
		}
		slices.SortStableFunc(all, func(a, b Entry) int {
			return cmp.Or(place(a)-place(b), strings.Compare(a.Name, b.Name))
		})
		for _, e := range all {
			name := e.Name
			if strings.ContainsAny(name, "/\x00") || name == "." || name == ".." || at == "" && number(e.ref) < 16 { // the disk itself has the first numbers
				continue
			}
			to := path.Join(at, name)
			if among(not, name) >= 0 {
				if at == "" && among(people, name) < 0 {
					if err := on(Own{Path: to, Why: errLeft}); err != nil {
						return err
					}
				}
				continue
			}
			if !e.Folder {
				if at == "" && among([]string{"pagefile.sys", "hiberfil.sys", "swapfile.sys", "bootmgr", "BOOTNXT", "BOOTSECT.BAK", "DumpStack.log.tmp", "DumpStack.log", "ntldr", "NTDETECT.COM", "boot.ini", "IO.SYS", "MSDOS.SYS", "CONFIG.SYS", "AUTOEXEC.BAT"}, name) >= 0 || len(before) > 0 && strings.HasPrefix(strings.ToLower(name), "ntuser") {
					continue
				}
				if err := on(d.own(e, to)); err != nil {
					return err
				}
				continue
			}
			if other, err := d.elsewhere(e.ref); err == nil && other { // another name of a folder that comes anyway, or one on another disk
				continue
			}
			if err := walk(e, to, nil, nil); err != nil {
				return err
			}
		}
		return nil
	}
	for _, where := range []string{"Users", "Documents and Settings", "Windows.old/Users", "Windows.old/Documents and Settings", "Windows.old.000/Users", "Windows.old.000/Documents and Settings"} {
		top, err := d.Find(where)
		if err != nil && !errors.Is(err, ErrMissing) {
			if err := on(Own{Path: where, Why: err}); err != nil {
				return err
			}
		}
		if err != nil || !top.Folder {
			continue
		}
		top.Name = path.Join(path.Dir(where), top.Name)
		if other, err := d.elsewhere(top.ref); err == nil && other {
			continue
		}
		all, err := d.names(top.ref)
		if err != nil {
			if err := on(Own{Path: top.Name, Changed: top.Changed, Why: err}); err != nil {
				return err
			}
			continue
		}
		if d.hurt[top.ref] {
			if err := on(Own{Path: top.Name + "/", Changed: top.Changed, Why: errPart}); err != nil {
				return err
			}
		}
		slices.SortFunc(all, func(a, b Entry) int {
			return cmp.Or(among(forAll, a.Name)-among(forAll, b.Name), strings.Compare(a.Name, b.Name))
		})
		for _, p := range all {
			if among(notUser, p.Name) >= 0 || strings.ContainsAny(p.Name, "/\x00") || p.Name == "." || p.Name == ".." {
				continue
			}
			if !p.Folder {
				if !strings.EqualFold(p.Name, "desktop.ini") {
					if err := on(d.own(p, path.Join(top.Name, p.Name))); err != nil {
						return err
					}
				}
				continue
			}
			if other, err := d.elsewhere(p.ref); err == nil && other {
				continue
			}
			at := path.Join(top.Name, p.Name)
			if err := walk(p, at, notHome, first); err != nil {
				return err
			}
			for _, l := range mail {
				if err := d.below(p, at, strings.Split(l, "/"), bad, func(e Entry, at string) error { return walk(e, at, nil, nil) }); err != nil {
					return err
				}
			}
		}
	}
	not := slices.Concat(notTop, people)
	if w, err := d.Find("Windows/System32"); err == nil && w.Folder {
		not = slices.Concat(not, notSys)
	}
	return walk(Entry{Folder: true, ref: 5}, "", not, nil)
}

// below finds the folders with these names below e. A star is each one. A damaged folder
// on the way there may hide them, so bad hears of it.
func (d *Disk) below(e Entry, at string, names []string, bad func(Entry, string, error) error, on func(Entry, string) error) error {
	if len(names) == 0 {
		return on(e, at)
	}
	all, err := d.names(e.ref)
	if err != nil {
		return bad(e, at, err)
	}
	if d.hurt[e.ref] {
		if err := bad(e, at+"/", errPart); err != nil {
			return err
		}
	}
	for _, n := range all {
		if n.Folder && (names[0] == "*" || strings.EqualFold(names[0], n.Name)) && !strings.ContainsAny(n.Name, "/\x00") && n.Name != "." && n.Name != ".." {
			if other, err := d.elsewhere(n.ref); err == nil && other {
				continue
			}
			if err := d.below(n, path.Join(at, n.Name), names[1:], bad, on); err != nil {
				return err
			}
		}
	}
	return nil
}

// own opens one of these files
func (d *Disk) own(e Entry, at string) (o Own) {
	o = Own{Path: at, Changed: e.Changed}
	defer sound(&o.Why)
	all, err := d.file(e.ref)
	if err != nil {
		o.Why = err
		return o
	}
	for _, a := range all {
		if a.kind == 0x80 && a.name == "" && a.b[8] != 0 && a.b.u16(12)&0x4000 != 0 {
			o.Why = ErrLocked
			return o
		} else if a.kind == 0x80 && a.name == "WofCompressedData" {
			o.Why = ErrElsewhere
			return o
		}
	}
	s, err := d.stream(all, 0x80, "")
	if err != nil {
		o.Why = err
		return o
	}
	switch tag, err := d.tag(all); {
	case err != nil && s.here == nil && s.missing() > 0: // it may be online only, or it has holes. Nobody can say that any more
		o.Why = err
		return o
	case tag == 0:
	case tag&0xffff0fff == 0x9000001a: // OneDrive and others: it is here, or there is only its name
		if s.here == nil && s.Size > 0 && s.missing() > 0 {
			o.Why = ErrOnline
			return o
		}
	case tag == 0xa000000c, tag == 0xa0000003: // another name of something else
		o.Why = ErrElsewhere
		return o
	case s.Size > 0 && s.here == nil && s.missing() >= s.Size:
		o.Why = ErrElsewhere
		return o
	}
	o.Content = s
	return o
}

// missing counts the bytes that have no place on the disk
func (s *Stream) missing() (n int64) {
	for _, r := range s.runs {
		if r.at < 0 {
			n += r.n * s.d.cluster
		}
	}
	return
}

// tag says who else has a hand in this file, 0: nobody
func (d *Disk) tag(all []attr) (int64, error) {
	s, err := d.stream(all, 0xc0, "")
	if errors.Is(err, ErrMissing) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	b := make(raw, 4)
	if n, err := s.ReadAt(b, 0); n < 4 {
		return 0, cmp.Or(err, errBroken)
	}
	return b.u32(0), nil
}

// elsewhere: this folder is only a sign that leads to another one
func (d *Disk) elsewhere(ref int64) (is bool, err error) {
	defer sound(&err)
	all, err := d.file(ref)
	if err != nil {
		return false, err
	}
	t, err := d.tag(all)
	return t == 0xa000000c || t == 0xa0000003, err
}
