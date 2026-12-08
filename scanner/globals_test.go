package scanner_test

import "testing"

func TestPackageGlobalsKeepTypesWithoutInventingConstantValues(t *testing.T) {
	s := scanFiles(t, map[string]string{"config/config.go": `package config
const Base="/v1";const Path=Base+"/orders"`, "main.go": `package app
import("example.test/app/config";"go.laravel.com/routing";"go.laravel.com/web")
type Service struct{};func(Service)Work(){}
var service=Service{};var alias=service
var mutable="/initial"
func Target(){};var callback=Target
func Run(){service.Work();alias.Work();callback()}
func Handler(*web.Request)*web.Response{return nil}
const Local=config.Path
func Web(r *routing.Router){r.Get(Local,Handler);r.Get(mutable,Handler)}
`})
	if !hasEdge(s, "fn::example.test/app.Run", "fn::example.test/app.Service.Work", "calls") {
		t.Fatal("global inferred receiver lost")
	}
	if !hasEdge(s, "fn::example.test/app.Run", "fn::example.test/app.Target", "possible-call") || hasEdge(s, "fn::example.test/app.Run", "fn::example.test/app.Target", "calls") {
		t.Fatal("mutable function value treated as definite")
	}
	fixtureNode(t, s, "route::GET::/v1/orders")
	for _, route := range findKind(s, "route") {
		if route.Data["uri"] == "/initial" {
			t.Fatal("mutable global path guessed")
		}
	}
	if !hasDiagnostic(s, "dynamic-route") || !hasDiagnostic(s, "conditional-binding") {
		t.Fatal("uncertainty missing")
	}
}
