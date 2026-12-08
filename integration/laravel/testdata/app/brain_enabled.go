//go:build braindev

package main

import (
	brainlaravel "github.com/jyoungblood/laravel-brain-go/integration/laravel"
	laravel "go.laravel.com"
)

func developmentPackages() []laravel.Package {
	return []laravel.Package{brainlaravel.New(brainlaravel.Options{})}
}
