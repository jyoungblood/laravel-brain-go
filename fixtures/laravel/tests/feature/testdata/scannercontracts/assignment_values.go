package scannercontracts

import "net/http"

func AssignmentFirst() string  { return "first" }
func AssignmentSecond() string { return "second" }
func ParenthesizedFunctionAssignment() string {
	selected := AssignmentFirst
	(selected) = AssignmentSecond
	return selected()
}
func ParenthesizedFunctionSwap() string {
	first, second := AssignmentFirst, AssignmentSecond
	(first), (second) = second, first
	return first() + ":" + second()
}
func ParenthesizedStringAssignment() string {
	value := "first"
	(value) += ":second"
	return value
}

func ParenthesizedHTTPRequest(client *http.Client) error {
	endpoint := "https://assignment.test"
	(endpoint) += "/second"
	response, err := client.Get(endpoint)
	if err == nil {
		response.Body.Close()
	}
	return err
}
