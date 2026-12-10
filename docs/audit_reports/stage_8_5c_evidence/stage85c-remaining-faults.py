from pathlib import Path
import subprocess,json
for fault in ['both_stop','redis','postgres','redis_delay','overlap']:
 d=Path('.tmp/stage85c-fault-'+fault)
 if d.exists():raise SystemExit('refuse existing evidence '+str(d))
 result=subprocess.run(['python','scripts/stage85c-fault-campaign.py','--fault',fault,'--disposable'])
 record=json.loads((d/'fault.json').read_bytes())
 if not record['injected'] or not record['restored']:raise SystemExit('fault not executed: '+fault)
 capture=subprocess.run(['python','.tmp/stage85c-capture.py',str(d)])
 if capture.returncode:raise SystemExit('capture failed: '+fault)
 subprocess.run(['python','.tmp/stage85c-recovery-analyze.py',str(d)],check=True)
 execution=json.loads((d/'stage_8_5b_3_readiness_capacity_execution.json').read_bytes())
 if execution.get('guard') or execution.get('guard_error'):raise SystemExit('resource gate: '+fault)
 print('CASE CAPTURED '+fault,flush=True)
