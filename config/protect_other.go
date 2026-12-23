//go:build !linux

package config

func protectMemory() error { return nil }
