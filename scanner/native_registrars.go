package scanner

import (
	"fmt"
	"go/ast"
	"strings"
)

// Extension hooks match fully qualified Go symbols so importing another
// package with the same short name cannot silently turn domain calls into
// framework registrations. Explicit hooks use the native argument contract.
func (r *runner) nativeRegistrars(call *ast.CallExpr, env *scope) {
	name := r.a.resolve(r.file, call.Fun, env)
	if name == "" {
		return
	}
	for _, configured := range r.a.opts.ChannelRegistrars {
		if name == configured && len(call.Args) > 1 {
			r.nativeChannel(call, "Private", env)
			break
		}
	}
	for _, configured := range r.a.opts.DispatchHelpers {
		if name == configured && len(call.Args) > 1 {
			r.dispatch(call.Args[1], env, "job", "dispatches")
			break
		}
	}
}

// Jobs and commands are registered as prototype values, which need not live
// in conventional directories or appear at a readable dispatch site.
func (a *analyzer) nativeRegisteredPrototypes() {
	for _, file := range a.files {
		ast.Inspect(file.tree, func(node ast.Node) bool {
			options, ok := node.(*ast.CompositeLit)
			if !ok || a.typeName(file, options.Type) != "go.laravel.com.Options" {
				return true
			}
			for _, entry := range options.Elts {
				field, ok := entry.(*ast.KeyValueExpr)
				if !ok || (exprText(field.Key) != "Jobs" && exprText(field.Key) != "Commands") {
					continue
				}
				kind := "job"
				if exprText(field.Key) == "Commands" {
					kind = "command"
				}
				a.nativePrototypes(file, field.Value, 0, kind)
			}
			return true
		})
	}
}

func (a *analyzer) nativePrototypes(file *sourceFile, expr ast.Expr, depth int, kind string) {
	if depth > 16 {
		return
	}
	if list, ok := expr.(*ast.CompositeLit); ok {
		if _, ok := list.Type.(*ast.ArrayType); ok {
			for _, entry := range list.Elts {
				a.nativePrototypes(file, entry, depth+1, kind)
			}
			return
		}
	}
	env := newScope(nil)
	name := a.resolve(file, expr, env)
	if ident, ok := expr.(*ast.Ident); ok {
		name = file.pkg + "." + ident.Name
	}
	if binding, ok := a.globals[name]; ok && binding.expr != nil {
		a.nativePrototypes(binding.file, binding.expr, depth+1, kind)
		return
	}
	if job := a.symbols[a.exprType(file, expr, env)]; job != nil && job.typ != nil {
		job.kind = kind
		a.nodes[job.id].Type = kind
		if kind == "job" {
			a.decorateJob(job)
		} else {
			n := a.nodes[job.id]
			if value, ok := a.constantMethod(job.name, "Name"); ok {
				n.Data["signature"] = value
				n.Data["name"] = value
			}
			if value, ok := a.constantMethod(job.name, "Description"); ok {
				n.Data["description"] = value
			}
			if run := a.symbols[job.name+".Run"]; run != nil {
				a.edge(job.id, run.id, "run", "command-to-action")
			}
			for _, schedule := range a.nodes {
				if schedule.Type == "schedule" && schedule.Data["type"] == "command" {
					words := strings.Fields(fmt.Sprint(schedule.Data["name"]))
					if len(words) > 0 && words[0] == n.Data["signature"] {
						a.edge(schedule.ID, n.ID, "runs", "schedule-to-command")
					}
				}
			}
		}
	}
}
