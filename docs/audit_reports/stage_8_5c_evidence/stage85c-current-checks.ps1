$ErrorActionPreference='Continue'
$values=@{};Get-Content .tmp/stage85b.env|ForEach-Object{$a=$_.Split('=',2);if($a.Count -eq 2){$values[$a[0]]=$a[1]}}
$env:GOCACHE=Join-Path (Get-Location) '.tmp/go-cache';$env:GOMAXPROCS='2';$env:GOMEMLIMIT='512MiB'
$env:RIDEFORGE_TEST_DATABASE_URL='postgres://postgres:'+$values.POSTGRES_PASSWORD+'@127.0.0.1:25433/stage85c_tests?sslmode=disable';$env:POSTGRES_TEST_DSN=$env:RIDEFORGE_TEST_DATABASE_URL
$env:RIDEFORGE_TEST_REDIS_ADDR='127.0.0.1:26382';$env:REDIS_TEST_ADDR=$env:RIDEFORGE_TEST_REDIS_ADDR
$env:RIDEFORGE_TEST_KAFKA_BROKERS='127.0.0.1:29093'
$env:RIDEFORGE_REQUIRE_POSTGRES_TESTS='1';$env:RIDEFORGE_REQUIRE_REDIS_TESTS='1';$env:RIDEFORGE_REQUIRE_KAFKA_TESTS='1'
go test '-ldflags=-linkmode=internal' -tags=integration -json -p 1 -count=1 '-coverprofile=.tmp/stage85c-native-current.cover' ./... > .tmp/stage85c-native-current.jsonl 2> .tmp/stage85c-native-current.stderr.log
$code=$LASTEXITCODE
@{exit_code=$code;finished_utc=[DateTime]::UtcNow.ToString('o');scope='current source, required services, integration tag, serial packages';database='stage85c_tests';redis='127.0.0.1:26382'}|ConvertTo-Json|Set-Content -Encoding utf8 .tmp/stage85c-native-current-execution.json
if($code -ne 0){exit $code}
go vet '-ldflags=-linkmode=internal' ./... *> .tmp/stage85c-current-vet.log
$vet=$LASTEXITCODE
go vet '-ldflags=-linkmode=internal' -tags=integration ./... *> .tmp/stage85c-current-vet-integration.log
$taggedVet=$LASTEXITCODE
@{default_exit_code=$vet;integration_exit_code=$taggedVet;finished_utc=[DateTime]::UtcNow.ToString('o')}|ConvertTo-Json|Set-Content -Encoding utf8 .tmp/stage85c-current-vet-execution.json
exit ([Math]::Max($vet,$taggedVet))
