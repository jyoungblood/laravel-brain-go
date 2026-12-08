package main

import (
	"app/bootstrap"
	laravel "go.laravel.com"
)

func main() { laravel.Run(bootstrap.Options()) }
