"""Resume synthetic clients after a fault; never mutate authoritative state by SQL."""
from pathlib import Path
import subprocess,json,time,uuid,base64,hmac,hashlib,urllib.request
from datetime import datetime,timezone
import sys
p=Path(sys.argv[1]);assert p.resolve().is_relative_to(Path('.tmp').resolve());p.mkdir(exist_ok=False)
def cmd(args):
 r=subprocess.run(args,capture_output=True,text=True,timeout=15)
 if r.returncode:raise RuntimeError('owned command failed')
 return r.stdout.strip()
assert json.loads(cmd(['docker','inspect','--format','{{json .Config.Labels}}','rideforge-readiness-postgres-1']))['com.docker.compose.project']=='rideforge-readiness'
values=dict(line.split('=',1) for line in Path('.tmp/stage85b.env').read_text().splitlines() if '=' in line)
def sql(q):return json.loads(cmd(['docker','exec','rideforge-readiness-postgres-1','psql','-U','postgres','-d','rideforge','-qAt','-v','ON_ERROR_STOP=1','-c',q]))
def active():return sql("SELECT COALESCE(json_agg(row_to_json(t)),'[]') FROM (SELECT id,driver_id,status FROM rides WHERE status IN ('ACCEPTED','ARRIVED','STARTED') ORDER BY id LIMIT 5000)t;")
def enc(x):return base64.urlsafe_b64encode(x).decode().rstrip('=')
def token(driver):
 unsigned=enc(b'{"alg":"HS256","typ":"JWT"}')+'.'+enc(json.dumps({'sub':driver,'aud':'rideforge-driver-lifecycle','exp':int(time.time())+60}).encode())
 return unsigned+'.'+enc(hmac.new(values['DRIVER_WS_JWT_SECRET'].encode(),unsigned.encode(),hashlib.sha256).digest())
result={'started_utc':datetime.now(timezone.utc).isoformat(),'before':active(),'commands':[]};started=time.monotonic()
try:
 for i,r in enumerate(result['before']):
  ride=str(uuid.UUID(r['id']));driver=str(uuid.UUID(r['driver_id']));operations={'ACCEPTED':['arrive','start','complete'],'ARRIVED':['start','complete'],'STARTED':['complete']}[r['status']]
  for op in operations+['complete']:
   if time.monotonic()-started>45:raise RuntimeError('bounded client resume exceeded')
   request=urllib.request.Request(f'http://127.0.0.1:{28080 if i%2==0 else 28083}/driver/rides/'+op,json.dumps({'ride_id':ride}).encode(),{'Content-Type':'application/json','Authorization':'Bearer '+token(driver)},method='POST')
   t=time.monotonic()
   with urllib.request.urlopen(request,timeout=10) as response:status=response.status
   result['commands'].append({'ride_id':ride,'operation':op,'status':status,'elapsed_ms':round((time.monotonic()-t)*1000,3)})
   if status!=200:raise RuntimeError('resume rejected')
 result['after']=active();result['passed']=not result['after']
 if not result['passed']:raise RuntimeError('active trips remain')
except Exception as e:
 result['passed']=False;result['failure']=type(e).__name__+': '+str(e)
finally:
 result['finished_utc']=datetime.now(timezone.utc).isoformat();(p/'client-resume.json').write_text(json.dumps(result,indent=2))
print(json.dumps({'resumed':len(result['before']),'passed':result['passed']}));raise SystemExit(0 if result['passed'] else 1)
