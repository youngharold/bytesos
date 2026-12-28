package link

import (
	"regexp"
	"strings"
	"testing"
)

func TestHide(t *testing.T) {
	for s, want := range map[string]string{
		`Module C:\Windows\System32\ntdll.dll failed`:                    `Module C:\Windows\System32\ntdll.dll failed`,
		`"C:\Program Files (x86)\Example\a.exe" -x`:                      `"C:\Program Files (x86)\Example\a.exe" -x`,
		`At C:\Users\anna\my letters\a.txt: denied`:                      `At [place of a file]: denied`,
		`"D:\Photos 2024\Anna.jpg" is open`:                              `"[place of a file]" is open`,
		`C:\Windows\..\Users\anna\x`:                                     `[place of a file]`,
		`file:///c:/Users/anna/x.txt`:                                    `file:///[place of a file]`,
		`c:/users/anna and C:\WindowsOld\x`:                              `[place of a file] [place of a file]`,
		`C:\Windows\x.dll and C:\Users\anna`:                             `C:\Windows\x.dll and [place of a file]`,
		`C:\Users\anna C:\Users\anna`:                                    `[place of a file] [place of a file]`,
		`C:\Users\a.. c:\Users\b`:                                        `[place of a file] [place of a file]`,
		`C:\\Users\\anna`:                                                `[place of a file]`,
		`C:\Users\x\Anna's divorce  papers.docx`:                         `[place of a file]`,
		`Example - System - 10.1.24.3`:                                   `Example - System - 10.1.24.3`,
		`copy \\server\share of anna\x y`:                                `copy [place in a network]`,
		`Drive C: is full, C:\ has 3 GB`:                                 `Drive C: is full, C:\ has 3 GB`,
		`mail anna.b+x@example.co.uk now`:                                `mail [mail address] now`,
		`HKU\S-1-5-21-1-2-3-1001\Software`:                               `HKU\[number of a person]\Software`,
		`S-1-5-18 is Windows`:                                            `S-1-5-18 is Windows`,
		`MAC 00-1A-2B-3C-4D-5E or 00:1a:2b:3c:4d:5e`:                     `MAC [address of a card] or [address of a card]`,
		`from 192.168.1.20 to fe80::1%12 and 2001:db8::8a2e`:             `from [address] to [address]%12 and [address]`,
		`driver v10.0.1.5, version 10.68.8.23`:                           `driver v10.0.1.5, version 10.68.8.23`,
		`10.0.26200.7462`:                                                `10.0.26200.7462`,
		`at 12:30:45 or 2026-12-28T10:00:00`:                             `at 12:30:45 or 2026-12-28T10:00:00`,
		`System::Data and a::b`:                                          `System::Data and a::b`,
		`Password: hello`:                                                `[a line about a password or key is left out]`,
		`    Schlüsselinhalt            : geheim12`:                      `[a line about a password or key is left out]`,
		`{"token":"abc"}`:                                                `[a line about a password or key is left out]`,
		`123456-123456-123456-123456-123456-123456-123456-123456`:        `[key]`,
		`ABCDE-12345-FGHIJ-67890-KLMNO`:                                  `[key]`,
		`x ` + strings.Repeat("a1B2", 12):                                `x [key]`,
		"one\nC:\\Users\\x\nthree":                                       "one\n[place of a file]\nthree",
		`error 0x80070005 in KB5099999, VEN_10EC&DEV_8168, 24H2, 1234:5`: `error 0x80070005 in KB5099999, VEN_10EC&DEV_8168, 24H2, 1234:5`,
	} {
		if got := Hide(s); got != want {
			t.Errorf("%q:\n got %q\nwant %q", s, got, want)
		}
	}
}

func TestHideNames(t *testing.T) {
	names := []string{"", "x", "Jo", "\u738b\u82b3", "Anna", "Anna Example", "PC.X (1)", "Jürgen"}
	for s, want := range map[string]string{
		"anna example and ANNA's": "[name] and [name]'s", "Annabel, Hanna, anna7": "Annabel, Hanna, anna7",
		"pc.x (1)": "[name]", "pcyx (1)": "pcyx (1)", "JÜRGEN,jürgen": "[name],[name]", "Jo has jo and Joe": "[name] has jo and Joe", "\u738b\u82b3\u7684\u7535\u8111": "[name]\u7684\u7535\u8111", "anna_x-anna": "[name]_x-[name]",
	} {
		if got := HideNames(s, names); got != want {
			t.Errorf("%q: %q", s, got)
		}
	}
}

func TestCleanText(t *testing.T) {
	if got := CleanText("\r\n\n a\x1b[31m b\u202e\tc  \r\n\n\n\nd\ufffd\n\n", 100); got != " a [31m b  c\n\nd" {
		t.Errorf("%q", got)
	}
	long := CleanText("first\n"+strings.Repeat("ä middle\n", 1000)+"last", 500)
	if len(long) > 500 || !strings.HasPrefix(long, "first\n") || !strings.HasSuffix(long, "\nlast") || !strings.Contains(long, "left out") {
		t.Error(len(long), long)
	}
}

func check(text string) (string, error) {
	m, err := Script{For: "x", Text: text, Minutes: 1}.Check()
	return strings.Join(m, " "), err
}

func TestScriptCheck(t *testing.T) {
	for s, want := range map[string]string{ // refused, and with what words
		"":                                 "empty",
		" \n ":                             "empty",
		"Get-Date\u200b":                   "shown differently",
		"Write-Output \u201cx\u201d":       "shown differently",
		"Get-D\u0430te":                    "shown differently",
		"a\r\nb":                           "shown differently",
		"a\x1b[2Jb":                        "shown differently",
		strings.Repeat("a", 201):           "wider than 200",
		strings.Repeat("a\n", 201):         "more than 200",
		strings.Repeat("abcdefgh\n", 1000): "longer than 8000",
		"Get-Date" + strings.Repeat(" ", 30) + "; Remove-Item x":  "gap",
		"Get-Date\n\n\n\n\n\nRemove-Item x":                       "gap",
		"iex (iwr http://x)":                                      "not shown",
		"i`e`x $a":                                                "not shown",
		"Invoke-Expression $x":                                    "not shown",
		"powershell -enc SQBFAFgAIABhAGIAYwBkAA==":                "another PowerShell",
		"powershell -ec SQBFAFg":                                  "another PowerShell",
		"powershell.exe x.ps1":                                    "another PowerShell",
		"Start-Process -Wait powershell":                          "another PowerShell",
		"Get-Date\n" + strings.Repeat("\t", 12) + "Remove-Item x": "gap",
		"schtasks `\n /create /tn x":                              "by itself later",
		"net user anna NewPass1":                                  "who may use",
		"net user anna /delete":                                   "who may use",
		"Remove-LocalUser anna":                                   "who may use",
		"Start-Process x -WindowStyle:Hidden":                     "hidden",
		"Start-Process x -WindowStyle \"Hidden\"":                 "hidden",
		"Invoke-CimMethod Win32_Process Create":                   "limit of time",
		"Stop-Service WinDefend":                                  "protection",
		"New-NetFirewallRule -Action Allow":                       "protection",
		"netsh advfirewall reset":                                 "protection",
		"Copy-Item x 'C:\\ProgramData\\Microsoft\\Windows\\Start Menu\\Programs\\Startup'":            "by itself later",
		"Set-ItemProperty 'HKLM:\\SOFTWARE\\Microsoft\\Windows NT\\CurrentVersion\\Winlogon' Shell x": "by itself later",
		"[Convert]::FromBase64String('x')":                  "not shown",
		"& ($a + $b)":                                       "not shown",
		"$x = & $y":                                         "not shown",
		"[scriptblock]::Create('x')":                        "not shown",
		"Get-Credential":                                    "passwords",
		"netsh wlan show profile x key=clear":               "passwords",
		"reg save HKLM\\SAM x":                              "passwords",
		"Set-MpPreference -DisableRealtimeMonitoring $true": "protection",
		"netsh advfirewall set allprofiles state off":       "protection",
		"Set-NetFirewallProfile -Enabled False":             "protection",
		"Clear-EventLog System":                             "deletes logs",
		"wevtutil cl System":                                "deletes logs",
		"vssadmin delete shadows /all":                      "deletes logs",
		"Format-Volume -DriveLetter D":                      "drives",
		"format d: /q":                                      "drives",
		"bcdedit /set x y":                                  "drives",
		"net user bob x /add":                               "who may use",
		"Enable-PSRemoting":                                 "who may use",
		"schtasks /run /tn x\nschtasks /create /tn x":       "by itself later",
		"Set-ItemProperty HKCU:\\Software\\Microsoft\\Windows\\CurrentVersion\\Run a b": "by itself later",
		"Start-Process x -WindowStyle Hidden":                                           "hidden",
		"Restart-Computer":                                                              "restarts",
		"shutdown /r":                                                                   "restarts",
	} {
		if m, err := check(s); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.60q: %v %v", s, m, err)
		}
	}
	for s, want := range map[string]string{ // allowed, and what a person is told
		"Get-Service Spooler\n\tWrite-Output 'x'":                    "",
		"Get-ChildItem | Format-Table Name":                          "",
		"Get-NetAdapter | Select-Object Name":                        "",
		"Remove-Item C:\\Windows\\Temp\\x.log":                       "deletes",
		"Restart-Service Spooler":                                    "service",
		"Set-ItemProperty HKLM:\\SOFTWARE\\X a 1":                    "registry",
		"Invoke-WebRequest https://example.org/x -OutFile x":         "internet",
		"pnputil /enum-drivers":                                      "driver",
		"Get-ItemProperty HKLM:\\SOFTWARE\\Microsoft\\PowerShell\\1": "",
		"& 'C:\\Users\\Public\\fix.bat'":                             "another file",
		"mshta https://example.org":                                  "another file",
		"Import-Module C:\\x":                                        "another file",
		"Stop-Process -Name x":                                       "ends programs",
	} {
		if m, err := check(s); err != nil || want == "" && m != "" || !strings.Contains(m, want) {
			t.Errorf("%q: %v %v", s, m, err)
		}
	}
}

func FuzzScript(f *testing.F) {
	for _, s := range []string{"Get-Date", "iex x", "a\n\n\tb", "\u202e", "powershell -enc AAAA"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if _, err := check(s); err != nil {
			return
		}
		if len(s) > maxScript || strings.IndexFunc(s, func(r rune) bool { return r != '\n' && r != '\t' && (r < ' ' || r > '~') }) >= 0 ||
			regexp.MustCompile(`(?i)\biex\b|invoke-expression`).MatchString(strings.ReplaceAll(s, "`", "")) {
			t.Errorf("%q", s)
		}
	})
}

// Nothing that has the form of something private is left, however it is mixed
func FuzzHide(f *testing.F) {
	for _, s := range []string{`C:\Users\a b\c`, "00:11:22:33:44:55", "a@b.example", `\\a\b`, "S-1-5-21-1-2", "fe80::1", "Anna 1.2.3.4"} {
		f.Add(s, "Anna")
	}
	f.Fuzz(func(t *testing.T, s, name string) {
		if len(s) > 2000 || len(name) > 50 {
			return
		}
		got := Hide(HideNames(CleanText(s, 1000), []string{name}))
		for _, x := range []string{`(?i)\b[a-z]:[\\/]+users\b`, `(?i)\b[0-9a-f]{2}(:[0-9a-f]{2}){5}\b`, `\bS-1-5-21-\d+\b`, `[a-z]+@[a-z]+\.[a-z]+`} {
			if regexp.MustCompile(x).MatchString(got) {
				t.Errorf("%q: %q", s, got)
			}
		}
	})
}
