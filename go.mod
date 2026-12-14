module lsp-trace

go 1.27.4

require (
	github.com/BurntSushi/toml v1.4.0
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.2
	gonum.org/v1/gonum v0.17.1-0.20260426204603-69ca49f456a7
	pgregory.net/rapid v1.2.0
)

require golang.org/x/text v0.23.0

require golang.org/x/sys v0.36.0

replace gonum.org/v1/gonum v0.17.1-0.20260426204603-69ca49f456a7 => ./third_party/gonum
