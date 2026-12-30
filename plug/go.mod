module bytesos/plug

go 1.25

require (
	bytesos/ai v0.0.0
	bytesos/cable v0.0.0
	bytesos/door v0.0.0
	bytesos/drivers v0.0.0
	bytesos/energy v0.0.0
	bytesos/internet v0.0.0
	bytesos/outside v0.0.0
	bytesos/programs v0.0.0
	bytesos/view v0.0.0
	bytesos/wifi v0.0.0
	bytesos/windows v0.0.0
)

require go.starlark.net v0.0.0 // indirect

replace (
	bytesos/ai => ../ai
	bytesos/cable => ../cable
	bytesos/door => ../door
	bytesos/drivers => ../drivers
	bytesos/energy => ../energy
	bytesos/internet => ../internet
	bytesos/outside => ../outside
	bytesos/programs => ../programs
	bytesos/view => ../view
	bytesos/wifi => ../wifi
	bytesos/windows => ../windows
	go.starlark.net => ../programs/starlark-go
)
