---
command: rc=0; for m in '.' 'practice-problems/go-api-versioning'; do echo "== $m"; (cd "$m" && go vet ./... && go test -race ./...) || rc=1; done; exit $rc
toolchain: go version
---

The code vets clean and every test passes under the race detector.
