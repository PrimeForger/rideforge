from pathlib import Path
import subprocess,json,time,shutil
output=Path('.tmp/stage85c-api-kill-smoke')
with Path('.tmp/stage85c-api-kill-smoke-controller.log').open('x') as log:
 subprocess.run(['powershell','-NoProfile','-File','scripts/stage853-readiness-run.ps1','-Mode','smoke','-Disposable','-OutputDirectory',str(output),'-TestBinary','.tmp/stage85c-final.test.exe'],stdout=log,stderr=subprocess.STDOUT)
execution=json.loads((output/'stage_8_5b_3_readiness_smoke_execution.json').read_bytes())
for suffix in ['log','err']:
 shutil.copyfile('.tmp/stage_8_5b_3_readiness_smoke.'+suffix,output/('benchmark.'+suffix))
if execution['exit_code'] or execution.get('guard') or execution.get('guard_error'):raise SystemExit('fresh API-kill smoke did not pass')
with Path('.tmp/stage85c-api-mid-completion-controller.log').open('x') as log:
 result=subprocess.run(['python','.tmp/stage85c-api-mid-completion.py','--disposable'],stdout=log,stderr=subprocess.STDOUT)
end=time.monotonic()+30
while time.monotonic()<end:
 q=subprocess.run(['docker','exec','rideforge-readiness-postgres-1','psql','-U','postgres','-d','rideforge','-qAt','-c','SELECT count(*) FROM outbox_events WHERE NOT published;'],capture_output=True,text=True,timeout=10)
 if q.returncode==0 and q.stdout.strip()=='0':break
 time.sleep(1)
else:raise SystemExit('API fault outbox did not drain')
subprocess.run(['python','.tmp/stage85c-capture.py','.tmp/stage85c-api-mid-completion'],check=True)
if result.returncode:raise SystemExit('API mid-completion test failed; see preserved case')
print('ACTUAL API KILL DURING BLOCKED COMPLETION PASSED',flush=True)
