from pathlib import Path
import subprocess,json,time,shutil

def run(args,log):
 with Path(log).open('x') as f:q=subprocess.run(args,stdout=f,stderr=subprocess.STDOUT)
 return q.returncode

def drain():
 end=time.monotonic()+30
 while time.monotonic()<end:
  q=subprocess.run(['docker','exec','rideforge-readiness-postgres-1','psql','-U','postgres','-d','rideforge','-qAt','-c','SELECT count(*) FROM outbox_events WHERE NOT published;'],capture_output=True,text=True,timeout=10)
  if q.returncode==0 and q.stdout.strip()=='0':return
  time.sleep(1)
 raise RuntimeError('outbox did not drain')

for label,flags in [('periodic-workers',[]),('with-workers',['--restart-workers'])]:
 output=Path('.tmp/stage85c-loss-smoke-'+label)
 args=['powershell','-NoProfile','-File','scripts/stage853-readiness-run.ps1','-Mode','smoke','-Disposable','-OutputDirectory',str(output),'-TestBinary','.tmp/stage85c-final.test.exe']
 run(args,'.tmp/stage85c-loss-smoke-'+label+'-controller.log')
 execution=json.loads((output/'stage_8_5b_3_readiness_smoke_execution.json').read_bytes())
 for suffix in ['log','err']:
  source=Path('.tmp/stage_8_5b_3_readiness_smoke.'+suffix)
  if source.exists():shutil.copyfile(source,output/('benchmark.'+suffix))
 if execution['exit_code']!=0 or execution.get('guard') or execution.get('guard_error'):raise SystemExit('fresh smoke did not pass: '+label)
 code=run(['python','.tmp/stage85c-redis-loss-run.py','--disposable',*flags],'.tmp/stage85c-redis-loss-'+label+'-controller.log')
 directory=Path('.tmp/stage85c-redis-loss-'+label)
 if directory.exists():
  drain();subprocess.run(['python','.tmp/stage85c-capture.py',str(directory)],check=True)
 if code:raise SystemExit('Redis loss case did not pass: '+label)
 print('FULL REDIS LOSS CAPTURED '+label,flush=True)
