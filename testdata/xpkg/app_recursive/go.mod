module example.com/app_recursive

go 1.27

require (
	example.com/storage v0.0.0
	example.com/processor_ok v0.0.0
	example.com/processor_retain v0.0.0
)

replace (
	example.com/storage => ../storage
	example.com/processor_ok => ../processor_ok
	example.com/processor_retain => ../processor_retain
)
