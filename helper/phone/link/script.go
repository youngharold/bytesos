package link

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Script is for what no known action covers. It is something else than all the
// other steps: a model has written it, nobody has tried it, and it can do
// everything. So it is off until somebody at the computer allows it for this
// visit, it is shown word for word, and each one needs a yes of its own. It may
// come only from a model that the owner has asked, never from a file, a page or
// anything that a computer says.
type Script struct {
	For     string `json:"for"`            // what it should do, in the words of whoever wrote it
	By      string `json:"by"`             // who wrote it
	Text    string `json:"text"`           // PowerShell
	Undo    string `json:"undo,omitempty"` // another one that takes it back
	Minutes int    `json:"minutes"`        // then it is stopped
	Look    string `json:"look,omitempty"` // the look that shows whether it helped
}

const (
	maxScript  = 8000 // letters: more than that nobody reads
	maxRows    = 200
	maxWide    = 200
	maxBlank   = 20 // blanks in a row, which could push something out of sight
	MaxMinutes = 30
)

// Check says why a script cannot be taken, and otherwise what a person should
// know about it. Both programs do this. It is a net for the mistakes of a model
// and no wall: whoever wants to can write around it. What protects is that a
// person reads it.
func (s Script) Check() (marks []string, err error) {
	if Clean(s.For, MaxLine) == "" {
		return nil, errors.New("the script does not say what it is for")
	}
	if len(Clean(s.For, 2*MaxLine)) > MaxLine {
		return nil, fmt.Errorf("what the script is for is longer than %d letters", MaxLine)
	}
	if s.Minutes < 1 || s.Minutes > MaxMinutes {
		return nil, fmt.Errorf("a script gets 1 to %d minutes", MaxMinutes)
	}
	if marks, err = checkText(s.Text); err != nil {
		return nil, err
	}
	if s.Undo != "" {
		if _, err := checkText(s.Undo); err != nil {
			return nil, fmt.Errorf("the way back: %w", err)
		}
	}
	return marks, nil
}

func checkText(s string) (marks []string, err error) {
	switch {
	case strings.TrimSpace(s) == "":
		return nil, errors.New("the script is empty")
	case len(s) > maxScript:
		return nil, fmt.Errorf("the script is longer than %d letters, and nobody would read it", maxScript)
	case strings.Count(s, "\n") >= maxRows:
		return nil, fmt.Errorf("the script has more than %d lines, and nobody would read it", maxRows)
	}
	empty := 0
	for i, l := range strings.Split(s, "\n") {
		// Outside of ASCII there are letters that look like others, letters that
		// nobody sees, and quotation marks that PowerShell takes for its own
		for _, r := range l {
			if r != '\t' && (r < ' ' || r > '~') {
				return nil, fmt.Errorf("line %d of the script has a letter in it that could be shown differently from what it does. Only plain ASCII is allowed", i+1)
			}
		}
		l = strings.ReplaceAll(l, "\t", "        ") // as wide as a screen may show it
		text := strings.TrimLeft(l, " ")
		if len(l) > maxWide {
			return nil, fmt.Errorf("line %d of the script is wider than %d letters", i+1, maxWide)
		}
		if strings.Contains(text, strings.Repeat(" ", maxBlank)) || len(l)-len(text) > 3*maxBlank {
			return nil, fmt.Errorf("line %d of the script has a gap in it that could push something out of sight", i+1)
		}
		if empty++; text != "" {
			empty = 0
		}
		if empty > 3 {
			return nil, fmt.Errorf("the script has a gap before line %d that could push something out of sight", i+1)
		}
	}
	plain := strings.ReplaceAll(s, "`\n", " ") // the line goes on
	plain = strings.ReplaceAll(plain, "`", "") // i`ex is iex for PowerShell
	for _, n := range never {
		if n.find.MatchString(plain) {
			return nil, errors.New("the script " + n.words)
		}
	}
	for _, m := range mark {
		if m.find.MatchString(plain) {
			marks = append(marks, "It "+m.words+".")
		}
	}
	return marks, nil
}

type words struct {
	find  *regexp.Regexp
	words string
}

func when(find, say string) words { return words{regexp.MustCompile(`(?im)` + find), say} }

// never: what the helper must not do for anybody, see docs/helper.md
var never = []words{
	when(`\biex\b|invoke-expression|frombase64string|scriptblock\]?::create|\.invokescript\(|(^|[;{(|=])\s*[&.]\s*[($]|reflection\.assembly|assembly\]::load`,
		"runs something that is not shown in it. That cannot be read before it runs"),
	when(`\b(powershell|pwsh)(\.exe)?["']?\s+["']?[-/]|\b(powershell|pwsh|powershell_ise)\.exe\b|start-process\s+.*\b(powershell|pwsh|cmd)\b`,
		"starts another PowerShell or command window, which would not be bound by these rules"),
	when(`win32_process\b[^;\n]*\bcreate\b|\bcreate\b[^;\n]*win32_process`, "starts something that my limit of time does not reach"),
	when(`get-credential|convertfrom-securestring|get-storedcredential|\bcmdkey\b|vaultcmd|passwordvault|cryptunprotectdata|protecteddata\]::unprotect|mimikatz|sekurlsa|\blsass\b|key\s*=\s*clear|login data|\breg(\.exe)?\s+save\b|hklm:?\\+(sam|security)\b|\\config\\(sam|security)\b|ntds\.dit`,
		"reads passwords or keys. The helper never does that"),
	when(`(set|add|remove)-mppreference|disableantispyware|disablerealtimemonitoring|uninstall-windowsfeature.*defender|netsh(\.exe)?\s+(adv)?firewall\b|(new|set|enable|disable|remove|copy|rename)-netfirewall|\benablelua\b|consentpromptbehavior|testsigning|nointegritychecks|manage-bde|disable-bitlocker|suspend-bitlocker|set-executionpolicy|\bverifiedandreputablepolicystate\b|smartscreenenabled|amsi(utils|initfailed|scanbuffer|context|enable)|\b(stop|set|suspend|remove|config|delete)(-service)?\b[^;\n]*\b(windefend|wdnissvc|wdfilter|sense|wscsvc|mpssvc|securityhealthservice|eventlog)\b`,
		"switches a protection of Windows off or on. Only the owner does that, in the settings of Windows"),
	when(`clear-eventlog|remove-eventlog|wevtutil(\.exe)?\s+(cl|clear-log)\b|vssadmin.*(delete|resize)|wbadmin.*delete|win32_shadowcopy|disable-computerrestore|remove-computerrestorepoint`,
		"deletes logs or ways back"),
	when(`format-volume|clear-disk|initialize-disk|remove-partition|\bdiskpart\b|\bformat(\.com)?\s+[a-z]:|\bcipher(\.exe)?\s+/w|\bbcdedit\b|\bbootrec\b|clear-tpm`,
		"changes how drives are divided, erased or started. There is no way back from a mistake there"),
	when(`(new|set|remove|rename|enable|disable)-localuser|(add|remove)-localgroupmember|\bnet1?(\.exe)?\s+(user|localgroup)\s+\S+\s+\S|enable-psremoting|fdenytsconnections`,
		"changes who may use this computer"),
	when(`register-scheduledtask|\bschtasks(\.exe)?\b.*/create|new-service\b|\bsc(\.exe)?\s+create\b|currentversion\\+(run(once)?|winlogon)\b|image file execution options|appinit_dlls|register-wmievent|set-wmiinstance.*__event|win32_startupcommand|programs\\+startup\b|shell:(common )?startup`,
		"leaves something behind that starts by itself later"),
	when(`-w[a-z]*(\s+|:)["']?hid|createnowindow`, "starts something hidden"),
	when(`restart-computer|stop-computer|\bshutdown(\.exe)?\b`, "restarts the computer or switches it off. A person does that"),
}

// mark: allowed, but a person should look twice
var mark = []words{
	when(`remove-item|\b(del|erase|rd|rmdir|rm|ri)\b\s|::delete\(|\.delete\(|clear-content|clear-recyclebin`, "deletes something"),
	when(`set-itemproperty|new-itemproperty|remove-itemproperty|\breg(\.exe)?\s+(add|delete|import)\b|\bregedit\b`, "changes the registry of Windows"),
	when(`https?://|invoke-webrequest|invoke-restmethod|\b(iwr|irm|curl|wget)\b|net\.webclient|downloadfile|downloadstring|start-bitstransfer|bitsadmin|certutil|\bwinget\b|install-(module|package|script)`,
		"loads something from the internet that is not shown here"),
	when(`(stop|start|restart|set|suspend|remove)-service|\bnet1?(\.exe)?\s+(stop|start)\b|\bsc(\.exe)?\s+(stop|start|config|delete)\b`, "stops, starts or changes a service"),
	when(`stop-process|taskkill|\bkill\b`, "ends programs. What is not saved in them is lost"),
	when(`takeown|icacls|set-acl|cacls`, "changes who may open files"),
	when(`pnputil|(enable|disable|remove|uninstall)-pnpdevice|add-windowsdriver|remove-windowsdriver|devcon`, "changes a driver or a device"),
	when(`(disable|enable|restart|set|new|remove)-net|\bnetsh\b|set-dnsclient|\bipconfig(\.exe)?\s+/(release|renew)|\broute(\.exe)?\s+(add|delete|change)`, "changes the network"),
	when(`remove-appx|uninstall-|\bmsiexec\b|dism(\.exe)?\s.*(add|remove|enable|disable)|(enable|disable)-windowsoptionalfeature`, "installs or removes a part of Windows or a program"),
	when(`(^|[;{(|=])\s*[&.]\s|import-module|\b(mshta|wscript|cscript|rundll32|regsvr32|cmd|wmic)\b|\badd-type\b|dllimport|start-process|\bstart\b\s|\.(exe|bat|cmd|ps1|psm1|vbs|js|hta|msi|dll)\b|invoke-(cim|wmi)method`,
		"starts another file or program, or uses the inside of Windows directly. What that does is not shown here"),
}
