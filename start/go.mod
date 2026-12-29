module bytesos/start

go 1.25

require (
	bytesos/door v0.0.0
	bytesos/outside v0.0.0
	bytesos/phone v0.0.0
)

replace (
	bytesos/door => ../door
	bytesos/outside => ../outside
	bytesos/phone => ../helper/phone
)
