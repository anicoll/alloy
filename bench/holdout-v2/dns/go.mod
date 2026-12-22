module holdoutv2/dns

go 1.27.5

require (
	github.com/miekg/dns v1.1.74
	holdoutv2/harness v0.0.0
)

require (
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
)

replace holdoutv2/harness => ../harness
