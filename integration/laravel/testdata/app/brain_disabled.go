//go:build !braindev

package main

import laravel "go.laravel.com"

func developmentPackages() []laravel.Package { return nil }
