import runpy,json,time,subprocess,shutil,sys
from pathlib import Path
from datetime import datetime,timezone
helper=runpy.run_path('scripts/stage85b-resource-sampler.py');output,stop,complete=map(Path,sys.argv[1:4]);n=0
with output.open('x') as f:
 while not stop.exists() and n<84:
  started=time.monotonic();row={'started_utc':datetime.now(timezone.utc).isoformat(),'host_generator':helper['windows_resource'](),'host_disk_free_bytes':shutil.disk_usage(Path.cwd()).free}
  q=subprocess.run(['docker','exec','rideforge-stage85c-startup-safety','sh','-c','cat /proc/meminfo /proc/vmstat'],capture_output=True,text=True,timeout=5)
  if q.returncode:raise RuntimeError('independent VM probe unavailable')
  row['docker_vm']={parts[0].rstrip(':'):int(parts[1]) for line in q.stdout.splitlines() if len(parts:=line.split())>=2 and parts[0].rstrip(':') in {'pswpin','pswpout','oom_kill','MemAvailable','SwapFree'}}
  names=['rideforge-readiness-'+role+'-1' for role in ['api-1','api-2','worker-1','worker-2','postgres','redis','redpanda']]
  q=subprocess.run(['docker','inspect','--format','{{.State.OOMKilled}}',*names],capture_output=True,text=True,timeout=5)
  if q.returncode:raise RuntimeError('owned container OOM status unavailable')
  row['container_oom_killed']='true' in q.stdout.splitlines();row['ended_utc']=datetime.now(timezone.utc).isoformat();f.write(json.dumps(row)+'\n');f.flush();n+=1;time.sleep(max(0,5-(time.monotonic()-started)))
complete.write_text(json.dumps({'samples':n,'status':'completed'}))
