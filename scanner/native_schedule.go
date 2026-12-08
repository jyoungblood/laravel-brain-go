package scanner

import (
	"fmt"
	"go/ast"
	"strconv"
	"strings"
)

// nativeSchedules preserves the actual order of fluent frequency changes. The
// framework mutates five independent cron fields; At changes only hour/minute.
func (a *analyzer) nativeSchedules() {
	for _, name := range a.symbolNames() {
		s := a.symbols[name]
		if s.fn == nil || s.fn.Body == nil {
			continue
		}
		seen := map[string]bool{}
		ast.Inspect(s.fn.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			_, _, chain := a.callRoot(s.file, call, a.functionScope(s))
			for _, base := range chain {
				if base.name != "Call" && base.name != "Command" && base.name != "Job" && base.name != "Exec" && base.name != "Shell" {
					continue
				}
				id := "schedule::" + digest(s.file.rel+fmt.Sprint(a.line(base.call))+exprText(base.call))
				n := a.nodes[id]
				if n == nil || seen[id] {
					continue
				}
				seen[id] = true
				fields := [5]string{"*", "*", "*", "*", "*"}
				known := true
				modifiers := []string{}
				conditions := []any{}
				repeat := 0
				for _, part := range chain {
					args := part.call.Args
					text := func(i int) (string, bool) {
						if i >= len(args) {
							return "", false
						}
						return a.stringValue(s.file, args[i], a.functionScope(s))
					}
					integer := func(i, lo, hi int) (string, bool) {
						if i >= len(args) {
							return "", false
						}
						v, ok := a.scheduleNumber(s.file, args[i])
						if !ok || v < lo || v > hi {
							return "", false
						}
						return strconv.Itoa(v), true
					}
					at := func(i int) bool {
						v, ok := text(i)
						if !ok {
							return false
						}
						parts := strings.Split(v, ":")
						if len(parts) != 2 {
							return false
						}
						hour, e1 := strconv.Atoi(parts[0])
						minute, e2 := strconv.Atoi(parts[1])
						if e1 != nil || e2 != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
							return false
						}
						fields[0] = strconv.Itoa(minute)
						fields[1] = strconv.Itoa(hour)
						return true
					}
					setInt := func(field, arg, lo, hi int) {
						v, ok := integer(arg, lo, hi)
						if !ok {
							known = false
						} else {
							fields[field] = v
						}
					}
					list := func(field, start, end, lo, hi int) {
						values := []string{}
						for i := start; i < end; i++ {
							v, ok := integer(i, lo, hi)
							if !ok {
								known = false
								return
							}
							values = append(values, v)
						}
						if len(values) == 0 {
							known = false
						} else {
							fields[field] = strings.Join(values, ",")
						}
					}
					switch part.name {
					case "Cron":
						v, ok := text(0)
						parts := strings.Fields(v)
						if !ok || len(parts) != 5 {
							known = false
						} else {
							copy(fields[:], parts)
						}
					case "EveryMinute":
						fields[0] = "*"
					case "EveryTwoMinutes", "EveryThreeMinutes", "EveryFourMinutes", "EveryFiveMinutes", "EveryTenMinutes", "EveryFifteenMinutes", "EveryThirtyMinutes":
						fields[0] = "*/" + map[string]string{"EveryTwoMinutes": "2", "EveryThreeMinutes": "3", "EveryFourMinutes": "4", "EveryFiveMinutes": "5", "EveryTenMinutes": "10", "EveryFifteenMinutes": "15", "EveryThirtyMinutes": "30"}[part.name]
					case "Hourly":
						fields[0] = "0"
						fields[1] = "*"
					case "HourlyAt":
						setInt(0, 0, 0, 59)
						fields[1] = "*"
					case "EveryTwoHours", "EveryThreeHours", "EveryFourHours", "EverySixHours":
						fields[0] = "0"
						fields[1] = "*/" + map[string]string{"EveryTwoHours": "2", "EveryThreeHours": "3", "EveryFourHours": "4", "EverySixHours": "6"}[part.name]
					case "Daily":
						fields[0] = "0"
						fields[1] = "0"
					case "DailyAt", "At":
						known = at(0) && known
					case "TwiceDaily", "TwiceDailyAt":
						list(1, 0, 2, 0, 23)
						fields[0] = "0"
						if part.name == "TwiceDailyAt" {
							setInt(0, 2, 0, 59)
						}
					case "Weekly":
						fields[0] = "0"
						fields[1] = "0"
						fields[4] = "0"
					case "WeeklyOn":
						setInt(4, 0, 0, 6)
						known = at(1) && known
					case "Days":
						list(4, 0, len(args), 0, 6)
					case "Weekdays":
						fields[4] = "1-5"
					case "Weekends":
						fields[4] = "0,6"
					case "Mondays", "Tuesdays", "Wednesdays", "Thursdays", "Fridays", "Saturdays", "Sundays":
						fields[4] = map[string]string{"Sundays": "0", "Mondays": "1", "Tuesdays": "2", "Wednesdays": "3", "Thursdays": "4", "Fridays": "5", "Saturdays": "6"}[part.name]
					case "Monthly":
						fields[0] = "0"
						fields[1] = "0"
						fields[2] = "1"
					case "MonthlyOn":
						setInt(2, 0, 1, 31)
						known = at(1) && known
					case "DaysOfMonth":
						fields[0] = "0"
						fields[1] = "0"
						list(2, 0, len(args), 1, 31)
					case "TwiceMonthly":
						list(2, 0, 2, 1, 31)
						known = at(2) && known
					case "LastDayOfMonth":
						fields[2] = "L"
						known = at(0) && known
					case "Quarterly":
						fields[0] = "0"
						fields[1] = "0"
						fields[2] = "1"
						fields[3] = "1,4,7,10"
					case "QuarterlyOn":
						setInt(2, 0, 1, 31)
						known = at(1) && known
						fields[3] = "1,4,7,10"
					case "Yearly":
						fields = [5]string{"0", "0", "1", "1", "*"}
					case "YearlyOn":
						setInt(3, 0, 1, 12)
						setInt(2, 1, 1, 31)
						known = at(2) && known
					case "EverySecond", "EveryTwoSeconds", "EveryFiveSeconds", "EveryTenSeconds", "EveryFifteenSeconds", "EveryTwentySeconds", "EveryThirtySeconds":
						repeat = map[string]int{"EverySecond": 1, "EveryTwoSeconds": 2, "EveryFiveSeconds": 5, "EveryTenSeconds": 10, "EveryFifteenSeconds": 15, "EveryTwentySeconds": 20, "EveryThirtySeconds": 30}[part.name]
					case "When", "Skip", "Between", "UnlessBetween", "Environments":
						values := []string{}
						for _, arg := range args {
							values = append(values, exprText(arg))
						}
						conditions = append(conditions, mapData("method", part.name, "arguments", values))
						modifiers = append(modifiers, part.name)
						n.Data["conditional"] = true
					case "WithoutOverlapping", "WithoutOverlappingFor", "OnOneRunner", "Blocking", "OnQueue", "OnConnection", "Before", "After", "OnSuccess", "OnFailure", "SendOutputTo", "AppendOutputTo":
						modifiers = append(modifiers, part.name)
					}
				}
				n.Data["expression"] = strings.Join(fields[:], " ")
				if !known {
					n.Data["expression"] = "{computed}"
					a.diag("dynamic-schedule", s.file.rel, a.line(base.call), "Schedule cadence contains a value unavailable to source analysis")
				}
				n.Data["cadenceKnown"] = known
				n.Data["conditions"] = conditions
				n.Data["modifiers"] = modifiers
				n.Data["repeatSeconds"] = repeat
			}
			return true
		})
	}
}

func (a *analyzer) scheduleNumber(file *sourceFile, expr ast.Expr) (int, bool) {
	if selector, ok := expr.(*ast.SelectorExpr); ok {
		if pkg, ok := selector.X.(*ast.Ident); ok && file.imports[pkg.Name] == "time" {
			constants := map[string]int{"Sunday": 0, "Monday": 1, "Tuesday": 2, "Wednesday": 3, "Thursday": 4, "Friday": 5, "Saturday": 6, "January": 1, "February": 2, "March": 3, "April": 4, "May": 5, "June": 6, "July": 7, "August": 8, "September": 9, "October": 10, "November": 11, "December": 12}
			v, ok := constants[selector.Sel.Name]
			return v, ok
		}
	}
	value, ok := a.nativeNumber(file, expr, 0)
	return int(value), ok && value == float64(int(value))
}
