package scopejob

import "errors"

// From baseline internal/scopejob/config.go; preserve the shared error contract.
var ErrInvalid = errors.New("invalid scope job contract or artifact")
