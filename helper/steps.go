package main

import (
	"context"
	"errors"
	"fmt"

	"bytesos/phone/link"
)

// planList is for several known actions, one after the other, as a larger model
// may propose them. The helper checks each of them itself, as if a person had
// asked for it alone, and says for each one what it would do and what its way
// back is. One yes counts for the whole list, because all of it is shown before.
// Scripts cannot be in it: each of those needs a yes of its own.
func (h *helper) planList(ctx context.Context, steps []link.Step) (p plan, err error) {
	if len(steps) == 0 || len(steps) > link.MaxSteps {
		return p, fmt.Errorf("a list has 1 to %d steps", link.MaxSteps)
	}
	points := h.points
	for i, s := range steps {
		one, err := h.planStep(ctx, s)
		if err != nil {
			return p, fmt.Errorf("step %d, %s: %w", i+1, link.Clean(s.Name, 40), err)
		}
		if one.point {
			points++
		}
		p.Minutes += one.Minutes
		p.list, p.Steps = append(p.list, one), append(p.Steps, one.Plan)
	}
	if points > mostPoints {
		return p, errors.New("these steps together need more restore points than one visit may make")
	}
	p.Name = "steps"
	p.Lines = []string{"Do this one step, and check afterwards whether it helped."}
	if len(steps) > 1 {
		p.Lines = []string{fmt.Sprintf("Do %d steps, one after the other. After each one I check whether it helped. When one did not, I stop and leave the rest.", len(steps))}
	}
	p.Back = "Each step has its own, and it stands with the step. What I can take back myself I take back one by one, each with its own yes."
	return
}

func (h *helper) planStep(ctx context.Context, s link.Step) (p plan, err error) {
	switch s.Do {
	case "look":
		x := find(s.Name, false)
		if x == nil || len(s.With) > 0 {
			return p, errors.New("I have no such look")
		}
		p.Name, p.Look, p.look, p.Minutes = x.Name, true, x.Name, 1
		p.Lines = []string{"Look: " + x.Does + ". I go on only if it is good."}
		p.Back = "None is needed, a look changes nothing."
		return
	case "fix":
		if s.Name == "undo" { // what it would take back does not exist yet
			return p, errors.New("taking something back is not for a list")
		}
		if p, err = h.plan(ctx, link.Ask{Do: "plan", Name: s.Name, With: s.With}); err == nil && ctx.Err() != nil {
			err = errors.New("Windows did not answer in time")
		}
		if p.compare = true; p.look == "" && err == nil {
			p.Lines = append(p.Lines, "There is no look that shows whether this helped. I go on when Windows says that it worked.")
		}
		return
	}
	return p, errors.New("a step is a look or a fix")
}

// oneByOne does a list. It stops at the first step that did not work or after
// which something looks worse. The step itself is finished, unless it is one that
// may be stopped, and everything before it stays as it is: each can be taken back
// alone.
func (h *helper) oneByOne(ctx, halt context.Context, p plan, step func(int, string), part func(link.Done)) (all link.Done) {
	n := len(p.list)
	all.Name, all.State, all.Back = p.Name, link.Good, p.Back
	stop := func(i int, why string, a ...any) link.Done {
		all.State = link.Bad
		all.Lines = []string{fmt.Sprintf("Step %d of %d, %s: ", i+1, n, p.list[i].Name) + fmt.Sprintf(why, a...)}
		if i > 0 {
			all.Lines = append(all.Lines, "The steps before it are done and stay.")
		}
		if i+1 < n {
			all.Lines = append(all.Lines, fmt.Sprintf("I did not begin %s after it.", many(n-i-1, "step", "steps")))
		}
		h.show("  " + all.Lines[0])
		return all
	}
	for i, one := range p.list {
		if halt.Err() != nil || h.leaving.Load() {
			return stop(i, "it was not begun, because you wanted to stop or the phone was gone.")
		}
		say := func(percent int, s string) {
			step((i*100+percent)/n, fmt.Sprintf("Step %d of %d, %s: %s", i+1, n, one.Name, s))
		}
		if one.do == nil {
			say(0, "looking")
			look, cancel := context.WithTimeout(halt, lookTime)
			f := h.look(look, find(one.look, false))
			late := look.Err() != nil
			if cancel(); late {
				return stop(i, "the look was broken off, or Windows did not answer in time.")
			}
			part(link.Done{Name: "look", State: f.State, Check: &f})
			if f.State != link.Good {
				return stop(i, "this is not good, so I stop here.")
			}
			continue
		}
		d := h.carryOut(ctx, halt, one, say)
		part(d)
		if d.State != link.Good {
			return stop(i, "it did not help as it should, so I stop here.")
		}
		if d.Restart {
			if all.Restart = true; i+1 < n {
				return stop(i+1, "it was not begun, because the computer needs a restart first.")
			}
		}
	}
	all.Lines = []string{fmt.Sprintf("All done: %s.", many(n, "step", "steps"))}
	return
}
