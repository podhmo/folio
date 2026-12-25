//go:build !linux && !darwin

package main

import "errors"

func (c *catalog) startAgent() (func(), error) {
	return nil, errors.New("--agent requires Linux or macOS; use FOLIO_RELOAD_TOKEN for HTTP notifications")
}
