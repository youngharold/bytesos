module bytesos/home

go 1.24

require (
	bytesos/ai v0.0.0
	bytesos/cable v0.0.0
	bytesos/door v0.0.0
	bytesos/drivers v0.0.0
	bytesos/wifi v0.0.0
	bytesos/windows v0.0.0
)

replace (
	bytesos/ai => ../ai
	bytesos/cable => ../cable
	bytesos/door => ../door
	bytesos/drivers => ../drivers
	bytesos/wifi => ../wifi
	bytesos/windows => ../windows
)
