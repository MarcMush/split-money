package web

import "embed"

// Files contains the templates and static assets used by the application.
//
//go:embed templates/* static/*
var Files embed.FS
