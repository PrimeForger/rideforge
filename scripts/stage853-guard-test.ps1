$ErrorActionPreference='Stop'
# Load only the pure read helper; never dot-source the disposable reset controller.
$tokens=$null;$errors=$null
$ast=[Management.Automation.Language.Parser]::ParseFile((Join-Path $PSScriptRoot 'stage853-readiness-run.ps1'),[ref]$tokens,[ref]$errors)
if($errors.Count){throw 'Capacity controller syntax errors'}
$definition=$ast.Find({param($node) $node -is [Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq 'Read-LastResourceSample'},$true)
if(!$definition){throw 'Read helper not found'}
Invoke-Expression $definition.Extent.Text
$file=Join-Path ([IO.Path]::GetTempPath()) ('rideforge-guard-'+[guid]::NewGuid().ToString('N')+'.jsonl')
try {
 $fresh=@{host_generator=@{memory_available_bytes=2GB};ended_utc=[DateTime]::UtcNow.ToString('o')}|ConvertTo-Json -Compress
 [IO.File]::WriteAllText($file,$fresh+"`n"+'{"incomplete":')
 if(!(Read-LastResourceSample $file)){throw 'Fresh complete sample before partial tail was lost'}
 $stale=@{host_generator=@{memory_available_bytes=2GB};ended_utc=[DateTime]::UtcNow.AddMinutes(-1).ToString('o')}|ConvertTo-Json -Compress
 [IO.File]::WriteAllText($file,$stale)
 if($null -ne (Read-LastResourceSample $file)){throw 'Stale sample must fail closed'}
 [IO.File]::WriteAllText($file,'{"host_generator":{"memory_available_bytes":2147483648},"ended_utc":"invalid"}')
 if($null -ne (Read-LastResourceSample $file)){throw 'Invalid sample timestamp must fail closed'}
 [IO.File]::WriteAllText($file,'[]')
 if($null -ne (Read-LastResourceSample $file)){throw 'Array is not a valid resource sample'}
 'PASS: fresh/partial-tail, stale, malformed timestamp and invalid shape'
}finally {Remove-Item -LiteralPath $file -Force -ErrorAction SilentlyContinue}
