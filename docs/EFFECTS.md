# Native HTTP, cache and security evidence

These collectors target the pinned release in `baseline.json`. The per-case decisions are in `dispositions-effects.json`; assertions are in `scanner/conformance_effects_test.go`.

HTTP uses `go.laravel.com/httpclient` and Go's `net/http`. Typed factories are resolved by package and receiver type. Builder parameters, local aliases and returned factory calls preserve known base URL, timeout and retry policy. Distinct runtime branches, unreadable factories, conditional property writes and mutated request fields retain unknown settings. The collector does not execute factories. A declared client remains an HTTP client even when its constructor is outside the source tree. Separate goroutine requests carry asynchronous metadata; Laravel Go has no PHP-style `Http::pool` aggregate.

Native cache methods use context as the first argument except lock construction. TTLs are durations, converted to seconds. `Pull` invalidates cache state. `Use` selects the store; `PutMany` exposes literal map keys. The release has no `Cache::tags`, `driver()` or PHP `cache()` helper. Constant strings are compiler-known values; unknown runtime keys remain computed. Concatenation and simple `fmt.Sprintf` formats retain named placeholders. Native implementation evidence: framework `cache/cache.go`, `cache/context.go`, `cache/lock.go`.

Auth analysis recognizes exact typed native middleware, promoted embedded middleware and aliases. An overriding `Handle` method prevents trusting an embedded guard. Custom middleware requires an explicit qualified glob. Laravel Go has no PHP string alias registry, built-in admin-role stack, or `auth.basic` alias. `ValidateSignature` provides native signed-route protection. Handler or reachable form `Authorize` calls to native `rate.Attempt` supply rate-limit evidence. These are source findings, not a security certification.

Standalone options:

```sh
laravel-brain scan --project ./app --no-http-calls --no-cache-operations
laravel-brain scan --project ./app --auth-middleware 'app/middleware.Guard' \
  --trusted-route-name 'webhooks.*' --trusted-route-uri '/callbacks/*'
```

Disabling either effect collector bypasses its analysis and omits its metadata while retaining ordinary function flow. Flags participate in the snapshot configuration fingerprint. Trusted-route flags suppress only the public-write heuristic; they do not authenticate a route.

Framework source: [cache](https://github.com/laravel/go-framework/tree/v0.2.0/cache), [HTTP client](https://github.com/laravel/go-framework/tree/v0.2.0/httpclient), [auth](https://github.com/laravel/go-framework/tree/v0.2.0/auth), [middleware](https://github.com/laravel/go-framework/tree/v0.2.0/middleware).
