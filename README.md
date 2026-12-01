# Ferret plugin prototype

The host discovers a running gRPC plugin with `client.Discover(ctx, conn)` and passes the resulting module to `ferret.WithModules`. The caller owns the connection and keeps it open through engine cleanup.

## Cursor ownership experiment

Run the subprocess test against the pinned Ferret v2.0.0-alpha.63 dependency.

```sh
go test -race -run '^TestCursorRoundTrip$' -count=1 ./pkg/client
```

The fixture exports `PROBE::OPEN()` and `PROBE::TAKE(cursor)`. Two FQL aliases advance a single server-side cursor to 1 and 2. Two independently opened cursors yield 1, 1, 2 when interleaved. The test checks the plugin's close counts and attempts to look up each released handle while the engine and plugin are still running.

The experiment exercises same-owner arguments and normal cleanup through the public module and resource APIs. Cancellation, result encoding, cross-plugin borrowing and event subscriptions are tracked in [ferret#1077](https://github.com/MontFerret/ferret/issues/1077).
