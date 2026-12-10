"""Owned dependency-order drill; no runtime timeout or policy changes."""
import subprocess,json,time,urllib.request,uuid
from pathlib import Path
from datetime import datetime,timezone
p=Path('.tmp/stage85c-startup-attempt2');p.mkdir(exist_ok=False)
apps=['rideforge-readiness-'+x+'-1' for x in ['api-1','api-2','worker-1','worker-2']];deps=['rideforge-readiness-'+x+'-1' for x in ['postgres','redis','redpanda']]
rows=[]
def now():return datetime.now(timezone.utc).isoformat()
def cmd(args,timeout=45):
 q=subprocess.run(args,capture_output=True,text=True,timeout=timeout)
 if q.returncode:raise RuntimeError(args[0]+' failed')
 return q.stdout.strip()
def snapshot(phase):
 r={'utc':now(),'phase':phase,'ready':{}}
 for port in [28082,28084,28085,28086]:
  try:
   with urllib.request.urlopen(f'http://127.0.0.1:{port}/readyz',timeout=.5) as q:r['ready'][str(port)]=q.status
  except Exception:r['ready'][str(port)]='unready'
 r['states']=cmd(['docker','inspect','--format','{{.Name}} {{.State.Status}} {{.State.ExitCode}} {{.RestartCount}}',*apps]);rows.append(r)
 (p/'timeline.json').write_text(json.dumps(rows,indent=2));return r
for target in apps+deps:
 assert json.loads(cmd(['docker','inspect','--format','{{json .Config.Labels}}',target]))['com.docker.compose.project']=='rideforge-readiness'
result={'started':now(),'passed':False}
try:
 snapshot('healthy_before')
 start=time.monotonic();cmd(['docker','stop','-t','20',*apps],100);result['idle_graceful_four_role_stop_seconds']=time.monotonic()-start;snapshot('apps_stopped')
 cmd(['docker','stop','-t','5',*deps],45)
 cmd(['docker','start',*apps]);time.sleep(7);assert all(v!='200' and v!=200 for v in snapshot('apps_started_without_dependencies')['ready'].values())
 cmd(['docker','start',deps[0]]);time.sleep(8);assert all(v!=200 for v in snapshot('postgres_only')['ready'].values())
 cmd(['docker','start',deps[1]])
 end=time.monotonic()+40
 while time.monotonic()<end:
  r=snapshot('postgres_and_redis')
  if r['ready']['28082']==200 and r['ready']['28084']==200:break
  time.sleep(2)
 else:raise RuntimeError('APIs did not recover with PG and Redis')
 assert r['ready']['28085']!=200 and r['ready']['28086']!=200
 cmd(['docker','start',deps[2]])
 end=time.monotonic()+90
 while time.monotonic()<end:
  r=snapshot('all_dependencies')
  if all(v==200 for v in r['ready'].values()):break
  time.sleep(2)
 else:raise RuntimeError('role readiness did not recover')
 end=time.monotonic()+90
 while time.monotonic()<end:
  group=cmd(['docker','exec',deps[2],'rpk','group','describe','matching-group','-X','brokers=redpanda:9092'])
  if 'Stable' in group and 'MEMBERS      2' in group:break
  time.sleep(2)
 else:raise RuntimeError('two-member group did not stabilize')
 (p/'final-group.txt').write_text(group);result['passed']=True
except Exception as e:result['failure']=type(e).__name__+': '+str(e)
finally:
 for target in deps+apps:
  try:cmd(['docker','start',target])
  except Exception:pass
 result['finished']=now();(p/'result.json').write_text(json.dumps(result,indent=2))
print(json.dumps(result));raise SystemExit(0 if result['passed'] else 1)
