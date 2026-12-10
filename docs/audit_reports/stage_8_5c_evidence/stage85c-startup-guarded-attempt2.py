from pathlib import Path
import subprocess,json,time,runpy
from datetime import datetime,timezone
prefix=Path('.tmp/stage85c-startup-guard-attempt2');assert not prefix.with_suffix('.jsonl').exists()
resources=prefix.with_suffix('.jsonl');stop=prefix.with_suffix('.stop');complete=prefix.with_suffix('.complete.json')
probe='rideforge-stage85c-startup-safety'
created=subprocess.run(['docker','run','-d','--name',probe,'--network','none','--read-only','--cap-drop','ALL','--security-opt','no-new-privileges','--label','rideforge.stage85c=startup-safety','redis:7.4.4','sleep','420'],capture_output=True,text=True,timeout=15)
if created.returncode:raise RuntimeError('owned independent safety probe could not start')
sampler=subprocess.Popen(['python','.tmp/stage85c-startup-safety-sampler.py',str(resources),str(stop),str(complete)],stdout=prefix.with_suffix('.log').open('x'),stderr=prefix.with_suffix('.err').open('x'))
helper=runpy.run_path('scripts/stage85c-fault-campaign.py')['last_sample'];started=time.monotonic();process=None;error=None;last_at=None;last_swap=None;pressure=0
try:
 process=subprocess.Popen(['python','.tmp/stage85c-startup-attempt2.py'],stdout=Path('.tmp/stage85c-startup-attempt2-controller.log').open('x'),stderr=subprocess.STDOUT)
 while process.poll() is None:
  sample=helper(resources)
  if sampler.poll() is not None:raise RuntimeError('sampler exited')
  if not sample:
   if time.monotonic()-started>30:raise RuntimeError('sample missing')
  else:
   if (datetime.now(timezone.utc)-datetime.fromisoformat(sample['ended_utc'])).total_seconds()>30 or sample['host_generator']['memory_available_bytes']<1073741824 or sample.get('host_disk_free_bytes',0)<5*1024**3 or sample.get('container_oom_killed'):raise RuntimeError('resource safety guard stopped startup drill')
   vm=sample.get('docker_vm',{})
   if sample['ended_utc']!=last_at and 'pswpin' in vm:
    swap=vm['pswpin']+vm['pswpout'];pressure=pressure+1 if last_swap is not None and swap-last_swap>10240 else 0;last_swap=swap;last_at=sample['ended_utc']
    if pressure>=3:raise RuntimeError('swap guard stopped startup drill')
  if time.monotonic()-started>360:raise RuntimeError('startup drill lifetime exceeded')
  time.sleep(.5)
 if process.returncode:raise RuntimeError('startup drill failed; see result')
except Exception as e:error=str(e)
finally:
 if process is not None and process.poll() is None:
  process.terminate();process.wait(timeout=10)
  for role in ['postgres','redis','redpanda','api-1','api-2','worker-1','worker-2']:
   target='rideforge-readiness-'+role+'-1'
   q=subprocess.run(['docker','inspect','--format','{{json .Config.Labels}}',target],capture_output=True,text=True,timeout=10)
   if q.returncode==0 and json.loads(q.stdout).get('com.docker.compose.project')=='rideforge-readiness':subprocess.run(['docker','start',target],capture_output=True,timeout=15)
 stop.write_text('stop')
 try:sampler.wait(timeout=25)
 except subprocess.TimeoutExpired:sampler.kill();sampler.wait(timeout=5)
 labels=subprocess.run(['docker','inspect','--format','{{json .Config.Labels}}',probe],capture_output=True,text=True,timeout=10)
 if labels.returncode==0 and json.loads(labels.stdout).get('rideforge.stage85c')=='startup-safety':subprocess.run(['docker','rm','-f',probe],capture_output=True,timeout=10)
 prefix.with_suffix('.execution.json').write_text(json.dumps({'error':error,'sampler_complete':json.loads(complete.read_text()) if complete.exists() else None},indent=2))
if error:raise SystemExit(error)
