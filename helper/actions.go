package main

import (
	"context"

	"bytesos/phone/link"
)

// action is one thing the helper can do. What is not in this list it cannot do,
// whoever asks for it.
type action struct {
	link.Action
	look func(*helper, context.Context) finding
	plan func(*helper, context.Context, map[string]string) (plan, error)
}

var actions []action

func init() { // the repairs look for each other in the list, so it is filled here
	actions = []action{
		{Action: link.Action{Name: "system", Does: "which Windows, which computer, when it was restarted", Reads: "WMI, version of Windows, whether a restart is waiting"}, look: (*helper).lookSystem},
		{Action: link.Action{Name: "space", Does: "how full the drives are, how much old temporary files take", Reads: "WMI, sizes and dates of temporary files"}, look: (*helper).lookSpace},
		{Action: link.Action{Name: "disks", Does: "health of the disks inside", Reads: "WMI: what the disks say about themselves"}, look: (*helper).lookDisks},
		{Action: link.Action{Name: "errors", Does: "serious errors of the last 14 days", Reads: "the logs System and Application, only numbers, times and names of programs"}, look: (*helper).lookErrors},
		{Action: link.Action{Name: "updates", Does: "last update, updates that failed", Reads: "the history of Windows Update"}, look: (*helper).lookUpdates},
		{Action: link.Action{Name: "devices", Does: "devices without a driver or with a fault", Reads: "WMI: the list of the Device Manager"}, look: (*helper).lookDevices},
		{Action: link.Action{Name: "autostart", Does: "programs that start with Windows", Reads: "the Run keys of the registry and the Startup folders"}, look: (*helper).lookAutostart},
		{Action: link.Action{Name: "virus", Does: "is the protection on, what did it find", Reads: "WMI: Microsoft Defender and the Security Center"}, look: (*helper).lookVirus},
		{Action: link.Action{Name: "network", Does: "address, router, names of websites, internet, proxy", Reads: "WMI, one ping to the router, the page with which Windows itself tests the internet"}, look: (*helper).lookNetwork},
		{Action: link.Action{Name: "load", Does: "how busy processor and memory are, and with what", Reads: "WMI: the numbers of the Task Manager"}, look: (*helper).lookLoad},
		{Action: link.Action{Name: "battery", Does: "how worn the battery is", Reads: "WMI, or the battery report of Windows"}, look: (*helper).lookBattery},
		{Action: link.Action{Name: "print", Does: "does the print service run, is a job stuck", Reads: "the service, number and age of the waiting jobs"}, look: (*helper).lookPrint},

		{Action: link.Action{Name: "temp", Fix: true, Does: "delete old temporary files", Reads: "the two folders for temporary files",
			Changes: "files older than 7 days in them are gone", Back: "none, and the plan says so"}, plan: (*helper).planTemp},
		{Action: link.Action{Name: "print", Fix: true, Does: "restart a stuck print queue", Reads: "the print service and its folder",
			Changes: "waiting jobs leave the queue, the service is restarted", Back: "the jobs can be put back until the helper ends"}, plan: (*helper).planPrint},
		{Action: link.Action{Name: "network", Fix: true, Does: "new address from the router, forget remembered names", Reads: "the network cards, never the phone's",
			Changes: "the address may be another one", Back: "none is needed"}, plan: (*helper).planNetwork},
		{Action: link.Action{Name: "files", Fix: true, Does: "check and repair the files of Windows, with DISM and SFC", Reads: "the files of Windows",
			Changes: "damaged ones are replaced by Microsoft's originals", Back: "a restore point is made first, if they are switched on"}, plan: (*helper).planFiles},
		{Action: link.Action{Name: "scan", Fix: true, Does: "search for viruses with Microsoft Defender", Reads: "files, as Defender does it",
			Changes: "Defender locks away what it finds", Back: "Protection history in Windows Security", Values: []link.Value{{Name: "how", What: "quick, or everything, which can take hours", One: []string{"quick", "full"}}}}, plan: (*helper).planScan},
		{Action: link.Action{Name: "autostart", Fix: true, Does: "switch off one program that starts with Windows, or on again", Reads: "the look autostart",
			Changes: "one note in the registry, the same that the Task Manager writes", Back: "it is switched back, also at a later visit or by hand",
			Values: []link.Value{{Name: "entry", What: "one of those that the look has found", From: "autostart"}, {Name: "switch", What: "off or on", One: []string{"off", "on"}}}}, plan: (*helper).planAutostart},
		{Action: link.Action{Name: "update", Fix: true, Does: "try a failed update again", Reads: "what Microsoft offers for this computer",
			Changes: "the update is loaded and installed", Back: "a restore point is made first, if they are switched on; many updates can be removed",
			Values: []link.Value{{Name: "update", What: "one of those that failed", From: "updates"}}}, plan: (*helper).planUpdate},
		{Action: link.Action{Name: "point", Fix: true, Does: "make a restore point", Reads: "whether they are switched on",
			Changes: "there is one more restore point", Back: "none is needed"}, plan: (*helper).planPoint},
		{Action: link.Action{Name: "report", Fix: true, Does: "leave a report for the owner", Reads: "what was done in this visit",
			Changes: "a text file on the desktop", Back: "the file is deleted"}, plan: (*helper).planReport},
		{Action: link.Action{Name: "undo", Fix: true, Does: "take a repair of this visit back", Reads: "what the helper has kept for it",
			Changes: "it is as before the repair", Back: "do the repair again", Values: []link.Value{{Name: "record", What: "the number of the repair"}}}, plan: (*helper).planUndo},
	}
}

func find(name string, fix bool) *action {
	for i := range actions {
		if a := &actions[i]; a.Name == name && a.Fix == fix {
			return a
		}
	}
	return nil
}
