$m=python -c "import runpy; print(runpy.run_path('scripts/stage85b-resource-sampler.py')['windows_resource']()['memory_available_bytes'])"
$code=$LASTEXITCODE
@{memory=$m;exit_code=$code;python=(Get-Command python).Source;cwd=(Get-Location).Path;reserve=1073741824}|ConvertTo-Json|Set-Content -Encoding utf8 .tmp/stage85c-nested-preflight.json
