package main

import (
	"context"

	"bytesos/phone/link"
)

// action is one thing the helper can do. What is not in link.Known it cannot do,
// whoever asks for it, except for scripts, see script.go.
type action struct {
	link.Action
	look func(*helper, context.Context) finding
	plan func(*helper, context.Context, map[string]string) (plan, error)
}

var looks = map[string]func(*helper, context.Context) finding{
	"system":    (*helper).lookSystem,
	"space":     (*helper).lookSpace,
	"disks":     (*helper).lookDisks,
	"errors":    (*helper).lookErrors,
	"updates":   (*helper).lookUpdates,
	"changes":   (*helper).lookChanges,
	"devices":   (*helper).lookDevices,
	"autostart": (*helper).lookAutostart,
	"virus":     (*helper).lookVirus,
	"network":   (*helper).lookNetwork,
	"load":      (*helper).lookLoad,
	"battery":   (*helper).lookBattery,
	"print":     (*helper).lookPrint,
}

var actions []action

func init() { // the repairs look for each other in the list, so it is filled here
	plans := map[string]func(*helper, context.Context, map[string]string) (plan, error){
		"temp":      (*helper).planTemp,
		"print":     (*helper).planPrint,
		"network":   (*helper).planNetwork,
		"files":     (*helper).planFiles,
		"scan":      (*helper).planScan,
		"autostart": (*helper).planAutostart,
		"update":    (*helper).planUpdate,
		"point":     (*helper).planPoint,
		"report":    (*helper).planReport,
		"undo":      (*helper).planUndo,
	}
	for _, a := range link.Known {
		if a.Fix {
			actions = append(actions, action{Action: a, plan: plans[a.Name]})
		} else {
			actions = append(actions, action{Action: a, look: looks[a.Name]})
		}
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
