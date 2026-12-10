from pathlib import Path
import subprocess,json,time
p=Path('.tmp/stage85c-fault-postgres-attempt2')
subprocess.run(['python','scripts/stage85c-fault-campaign.py','--fault','postgres','--attempt','2','--disposable'],check=True)
f=json.loads((p/'fault.json').read_bytes());assert f['injected'] and f['restored']
subprocess.run(['python','.tmp/stage85c-capture.py',str(p)],check=True)
subprocess.run(['python','.tmp/stage85c-recovery-analyze.py',str(p)],check=True)
subprocess.run(['python','.tmp/stage85c-resume-clients.py',str(p/'client-recovery')],check=True)
end=time.monotonic()+30
while time.monotonic()<end:
 q=subprocess.run(['docker','exec','rideforge-readiness-postgres-1','psql','-U','postgres','-d','rideforge','-qAt','-c','SELECT count(*) FROM outbox_events WHERE NOT published;'],capture_output=True,text=True,timeout=10)
 if q.returncode==0 and q.stdout.strip()=='0':break
 time.sleep(1)
else:raise SystemExit('after-resume outbox did not drain')
subprocess.run(['python','.tmp/stage85c-capture.py',str(p/'client-recovery')],check=True)
print('PostgreSQL fault and separate client-resumption evidence captured.',flush=True)
