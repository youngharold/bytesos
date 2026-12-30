module bytesos/start

go 1.25

require (
	bytesos/ai v0.0.0
	bytesos/cable v0.0.0
	bytesos/door v0.0.0
	bytesos/energy v0.0.0
	bytesos/lights v0.0.0
	bytesos/matter v0.0.0
	bytesos/outside v0.0.0
	bytesos/phone v0.0.0
	bytesos/programs v0.0.0
	bytesos/tv v0.0.0
	bytesos/view v0.0.0
)

require go.starlark.net v0.0.0 // indirect

replace (
	bytesos/ai => ../ai
	bytesos/cable => ../cable
	bytesos/door => ../door
	bytesos/energy => ../energy
	bytesos/lights => ../lights
	bytesos/matter => ../matter
	bytesos/outside => ../outside
	bytesos/phone => ../helper/phone
	bytesos/programs => ../programs
	bytesos/tv => ../tv
	bytesos/view => ../view
	go.starlark.net => ../programs/starlark-go
)
