$ErrorActionPreference='Continue'
$PSDefaultParameterValues['Out-File:Encoding']='utf8'
$v=@{};Get-Content .tmp/stage85b.env|ForEach-Object{$a=$_.Split('=',2);if($a.Count -eq 2){$v[$a[0]]=$a[1]}}
$path=Join-Path (Get-Location) '.tmp/stage85c-race-current.env'
$lines=@(('RIDEFORGE_TEST_DATABASE_URL=postgres://postgres:'+$v.POSTGRES_PASSWORD+'@postgres:5432/stage85c_tests?sslmode=disable'),('POSTGRES_TEST_DSN=postgres://postgres:'+$v.POSTGRES_PASSWORD+'@postgres:5432/stage85c_tests?sslmode=disable'),'RIDEFORGE_TEST_REDIS_ADDR=host.docker.internal:26382','REDIS_TEST_ADDR=host.docker.internal:26382','RIDEFORGE_TEST_KAFKA_BROKERS=redpanda:9092','RIDEFORGE_REQUIRE_POSTGRES_TESTS=1','RIDEFORGE_REQUIRE_REDIS_TESTS=1','RIDEFORGE_REQUIRE_KAFKA_TESTS=1','GOMAXPROCS=2','GOMEMLIMIT=512MiB')
[IO.File]::WriteAllLines($path,$lines,(New-Object Text.UTF8Encoding($false)))
try{docker run --rm --name rideforge-stage85c-race-current --network rideforge-readiness_default --env-file $path -v rideforge-stage85c-race-cache:/root/.cache/go-build rideforge-stage85c-race-current:local go test -tags=integration -json -race -p 1 -count=1 ./... > .tmp/stage85c-linux-race-current.jsonl 2> .tmp/stage85c-linux-race-current.stderr.log;$code=$LASTEXITCODE}
finally{Remove-Item -LiteralPath $path -Force}
@{exit_code=$code;finished_utc=[DateTime]::UtcNow.ToString('o');redis_endpoint='host.docker.internal:26382';database='stage85c_tests'}|ConvertTo-Json|Set-Content -Encoding utf8 .tmp/stage85c-linux-race-current-execution.json
exit $code
