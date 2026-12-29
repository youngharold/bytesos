package main

import "errors"

// riseHere shows when this computer starts by itself, and changes it after a yes
func riseHere(f *face, sys string) error {
	if guarded(sys) {
		return errors.New("its BIOS has a password for its settings. BytesOS does not try to get around it. Who knows the password can change them in the menu of the BIOS")
	}
	for {
		var all []setting
		for _, s := range settingsIn(sys) {
			if s.read() {
				all = append(all, s)
			}
		}
		if len(all) == 0 {
			return errors.New("its BIOS does not say what can be set there")
		}
		n, ok := 0, true
		if len(all) > 1 {
			if n, ok = f.choose(whichSetting(all), len(all)); !ok {
				return nil
			}
		}
		s := all[n]
		v, ok := f.choose(whichValue(s), len(s.can))
		if !ok || s.can[v] == s.now {
			if len(all) > 1 {
				continue
			}
			return nil
		}
		if !isYes(f.ask(maySet(s, s.can[v]), patience, nil), "yes") {
			continue
		}
		was := s.now
		if err := s.set(s.can[v]); err != nil {
			return err
		}
		note("BIOS: %s, from %s to %s, now %s", s.title, was, s.can[v], s.now)
		f.ask(isSet(s, s.can[v]), patience, nil)
		return nil
	}
}
