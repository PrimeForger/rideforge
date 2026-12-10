from pathlib import Path
import subprocess,json,sys,runpy
p=Path(sys.argv[1]);assert p.resolve().is_relative_to(Path('.tmp').resolve())
def cmd(args):
 r=subprocess.run(args,capture_output=True,text=True,timeout=40)
 if r.returncode:raise RuntimeError(args[0]+': '+r.stderr[:200])
 return r.stdout.strip()
labels=json.loads(cmd(['docker','inspect','--format','{{json .Config.Labels}}','rideforge-readiness-postgres-1']))
assert labels['com.docker.compose.project']=='rideforge-readiness'
sql=Path('scripts/stage853-capacity-invariants.sql').read_text()
q=subprocess.run(['docker','exec','-i','rideforge-readiness-postgres-1','psql','-U','postgres','-d','rideforge','-qAt','-v','ON_ERROR_STOP=1'],input=sql,capture_output=True,text=True,timeout=30)
assert q.returncode==0,q.stderr
obj=json.loads(q.stdout);(p/'invariants.json').write_text(json.dumps(obj,indent=2))
for name,args in [('final-group.txt',['docker','exec','rideforge-readiness-redpanda-1','rpk','group','describe','matching-group','-X','brokers=redpanda:9092']),('final-dlq.txt',['docker','exec','rideforge-readiness-redpanda-1','rpk','topic','describe','ride.events.dlq','-p','-X','brokers=redpanda:9092']),('final-demand.txt',['docker','exec','rideforge-readiness-redis-1','redis-cli','SCARD','demand:rides']),('processes.txt',['docker','inspect','--format','{{.Name}} {{.Config.Hostname}} {{.State.Pid}} {{.RestartCount}} {{.Image}}','rideforge-readiness-api-1-1','rideforge-readiness-api-2-1','rideforge-readiness-worker-1-1','rideforge-readiness-worker-2-1'])]:
 (p/name).write_text(cmd(args))
lua="local cursor='0'; local n=0; local active=0; local rounds=0; repeat local page=redis.call('SCAN',cursor,'MATCH','demand:ride:*','COUNT',128); cursor=page[1]; rounds=rounds+1; for _,k in ipairs(page[2]) do n=n+1; if redis.call('HGET',k,'active')=='1' then active=active+1 end end until cursor=='0' or rounds>=100; local cells=redis.call('SMEMBERS','demand:h3:cells'); local memberships=0; for _,c in ipairs(cells) do memberships=memberships+redis.call('ZCARD','demand:h3:'..c..':rides') end; return cjson.encode({scan_complete=cursor=='0',ride_records=n,active_records=active,cells=#cells,cell_memberships=memberships})"
demand=json.loads(cmd(['docker','exec','rideforge-readiness-redis-1','redis-cli','--raw','EVAL',lua,'0']))
(p/'final-demand-verified.json').write_text(json.dumps(demand,indent=2));assert demand['scan_complete']
raw=p/'stage_8_5b_3_readiness_capacity_raw.json';resources=p/'stage_8_5b_3_readiness_capacity_resources.jsonl' 
if raw.exists():
 result=runpy.run_path('scripts/stage853-readiness-analyze.py')['summarize'](json.loads(raw.read_bytes()),resources)
 (p/'summary.json').write_text(json.dumps(result,indent=2))
 print(json.dumps({k:result[k] for k in ['requested','completed','offer_ms','failures']}))
values=dict(line.split('=',1) for line in Path('.tmp/stage85b.env').read_text().splitlines() if '=' in line)
for role in ['api-1','api-2','worker-1','worker-2']:
 q=subprocess.run(['docker','logs','--tail','1500','rideforge-readiness-'+role+'-1'],capture_output=True,text=True,timeout=20)
 log=q.stdout+q.stderr
 for key,value in values.items():
  if value and ('PASSWORD' in key or 'SECRET' in key or 'TOKEN' in key):log=log.replace(value,'[REDACTED]')
 (p/(role+'-runtime.log')).write_text(log)
print(json.dumps(obj))
