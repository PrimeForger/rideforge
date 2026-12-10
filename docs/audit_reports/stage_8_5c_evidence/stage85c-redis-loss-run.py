"""Owned disposable complete Redis loss, with and without worker restart."""
import argparse,json,os,subprocess,time,urllib.request,uuid,runpy
from datetime import datetime,timezone
from pathlib import Path

def utc():return datetime.now(timezone.utc).isoformat()
def cmd(args,timeout=15,input=None):
 p=subprocess.run(args,input=input,capture_output=True,text=True,timeout=timeout)
 if p.returncode:raise RuntimeError('owned dependency command failed: '+args[0])
 return p.stdout.strip()
def sql(q):return json.loads(cmd(['docker','exec','rideforge-readiness-postgres-1','psql','-U','postgres','-d','rideforge','-qAt','-v','ON_ERROR_STOP=1','-c',q]))
def redis(*args):return cmd(['docker','exec','rideforge-readiness-redis-1','redis-cli','--raw',*args])
def post(path,data):
 r=urllib.request.Request('http://127.0.0.1:28080'+path,json.dumps(data).encode(),{'Content-Type':'application/json'},method='POST')
 with urllib.request.urlopen(r,timeout=5) as response:return json.loads(response.read())
def state(ids):return sql("SELECT json_build_object('at',clock_timestamp(),'rides',(SELECT json_agg(row_to_json(t)) FROM (SELECT id,status,dispatch_attempt,version FROM rides WHERE id IN ("+','.join("'"+str(uuid.UUID(x))+"'" for x in ids)+"))t));")

def main():
 p=argparse.ArgumentParser();p.add_argument('--restart-workers',action='store_true');p.add_argument('--disposable',action='store_true');args=p.parse_args()
 if not args.disposable:p.error('explicit disposable required')
 name='with-workers' if args.restart_workers else 'periodic-workers'
 directory=Path('.tmp/stage85c-redis-loss-'+name);directory.mkdir(exist_ok=False)
 values=dict(line.split('=',1) for line in Path('.tmp/stage85b.env').read_text().splitlines() if '=' in line)
 env=os.environ.copy();env.update({'POSTGRES_TEST_DSN':'postgres://postgres:'+values['POSTGRES_PASSWORD']+'@127.0.0.1:25433/rideforge?sslmode=disable','DRIVER_WS_JWT_SECRET':values['DRIVER_WS_JWT_SECRET'],'REDIS_TEST_ADDR':'127.0.0.1:26380','STAGE84_API1_URL':'http://127.0.0.1:28080','STAGE84_API2_URL':'http://127.0.0.1:28083','STAGE85B_DISPOSABLE':'1','STAGE853_PROBE':'1','STAGE85C_LONG_RECOVERY':'1','STAGE853_CAPACITY_DIAGNOSTICS':'1'})
 for key,suffix in [('STAGE853_PROBE_READY','ready.json'),('STAGE853_PROBE_RELEASE','release'),('STAGE853_PROBE_RESULT','probe.json')]:env[key]=str((directory/suffix).resolve())
 for target in ['postgres','redis','api-1','api-2','worker-1','worker-2']:
  labels=json.loads(cmd(['docker','inspect','--format','{{json .Config.Labels}}','rideforge-readiness-'+target+('-1' if target in ['postgres','redis'] else '-1')]))
  if labels.get('com.docker.compose.project')!='rideforge-readiness':raise RuntimeError('owned target missing')
 resources=directory/'resources.jsonl';stop=directory/'sampler.stop';complete=directory/'sampler-complete.json'
 sampler=subprocess.Popen(['python','scripts/stage85b-resource-sampler.py','--project','rideforge-readiness','--result',str(resources),'--stop-file',str(stop),'--completion-file',str(complete),'--seconds','700','--interval','5'],env=env,stdout=(directory/'sampler.log').open('w'),stderr=(directory/'sampler.err').open('w'))
 helper=runpy.run_path('scripts/stage85c-fault-campaign.py')['last_sample'];last_at=None;previous_swap=None;pressure=0;started=time.monotonic()
 def guard():
  nonlocal last_at,previous_swap,pressure
  sample=helper(resources)
  if sampler.poll() is not None:raise RuntimeError('resource sampler exited')
  if not sample:
   if time.monotonic()-started>30:raise RuntimeError('resource sample unavailable')
   return
  age=(datetime.now(timezone.utc)-datetime.fromisoformat(sample['ended_utc'])).total_seconds()
  if age>30 or sample['host_generator']['memory_available_bytes']<1073741824 or sample.get('container_oom_killed') or sample.get('host_disk_free_bytes',0)<5*1024**3:raise RuntimeError('resource safety guard stopped recovery diagnostic')
  vm=sample.get('docker_vm',{})
  if sample['ended_utc']!=last_at and 'pswpin' in vm:
   swap=vm['pswpin']+vm['pswpout'];pressure=pressure+1 if previous_swap is not None and swap-previous_swap>10240 else 0;previous_swap=swap;last_at=sample['ended_utc']
   if pressure>=3:raise RuntimeError('sustained swap guard stopped recovery diagnostic')
 def wait(predicate,seconds,message):
  end=time.monotonic()+seconds
  while time.monotonic()<end:
   guard()
   if predicate():return
   time.sleep(.5)
  raise RuntimeError(message)
 process=None;result={'case':name,'started_utc':utc()};failure=None
 try:
  process=subprocess.Popen([str(Path('.tmp/stage85c-final.test.exe').resolve()),'-test.v','-test.timeout=9m','-test.run=^TestStage853LifecycleProbe$'],env=env,stdout=(directory/'probe.log').open('w'),stderr=(directory/'probe.err').open('w'))
  wait(lambda:Path(env['STAGE853_PROBE_READY']).exists(),60,'BUSY trip barrier missing')
  ids=json.loads(Path(env['STAGE853_PROBE_READY']).read_text());driver=str(uuid.UUID(ids['driver_id']));trip=str(uuid.UUID(ids['ride_id']))
  point=sql("SELECT json_build_object('lat',pickup_latitude,'lng',pickup_longitude) FROM rides WHERE id='"+trip+"';")
  extra=post('/rides',{'rider_id':str(uuid.uuid4()),'pickup_latitude':point['lat'],'pickup_longitude':point['lng'],'destination_latitude':point['lat'],'destination_longitude':point['lng']})['ride_id'];extra=str(uuid.UUID(extra));result.update(driver_id=driver,trip_id=trip,no_supply_ride=extra)
  wait(lambda:redis('HGET','demand:ride:'+extra,'active')=='1',20,'active demand fixture missing')
  result['before']=state([trip,extra]);result['processes_before']=cmd(['docker','inspect','--format','{{.Name}} {{.State.Pid}} {{.RestartCount}}','rideforge-readiness-api-1-1','rideforge-readiness-api-2-1','rideforge-readiness-worker-1-1','rideforge-readiness-worker-2-1'])
  result['flush_started_utc']=utc();result['flush_transaction_reply']=cmd(['docker','exec','-i','rideforge-readiness-redis-1','redis-cli','--raw'],input='MULTI\nFLUSHALL\nDBSIZE\nEXEC\n')
  if result['flush_transaction_reply'].splitlines()[-1]!='0':raise RuntimeError('complete Redis loss not proved')
  if redis('EXISTS','driver:location_session:'+driver,'driver:session:'+driver)!='0':raise RuntimeError('lost sessions unexpectedly retained')
  if redis('SISMEMBER','drivers:online',driver)!='0' or redis('EXISTS','driver:h3_cell:'+driver)!='0':raise RuntimeError('lost historical supply was immediately restored')
  if args.restart_workers:
   result['workers_restart_started_utc']=utc();cmd(['docker','restart','rideforge-readiness-worker-1-1','rideforge-readiness-worker-2-1'],45);result['workers_restart_completed_utc']=utc()
  deadline=35 if args.restart_workers else 330
  wait(lambda:redis('HGET','driver:'+driver,'status')=='BUSY',deadline,'durable BUSY projection did not recover')
  result['status_recovered_utc']=utc()
  if args.restart_workers:
   wait(lambda:redis('HGET','demand:ride:'+extra,'active')=='1',10,'startup did not reconstruct active demand')
   result['active_demand_reconstructed']=True
  else:
   wait(lambda:any(r['id']==extra and r['status']=='MATCHING_FAILED' for r in state([extra])['rides']),15,'bounded no-supply outcome did not terminate')
   if redis('HGET','demand:ride:'+extra,'active')=='1':raise RuntimeError('periodic recovery resurrected terminal demand')
   result['terminal_demand_not_resurrected']=True
  if redis('SISMEMBER','drivers:online',driver)!='0' or redis('ZSCORE','drivers:geo',driver)!='' or redis('EXISTS','driver:h3_cell:'+driver)!='0':raise RuntimeError('BUSY reconstruction exposed supply')
  result['processes_after_rebuild']=cmd(['docker','inspect','--format','{{.Name}} {{.State.Pid}} {{.RestartCount}}','rideforge-readiness-api-1-1','rideforge-readiness-api-2-1','rideforge-readiness-worker-1-1','rideforge-readiness-worker-2-1'])
  if not args.restart_workers and result['processes_after_rebuild']!=result['processes_before']:raise RuntimeError('periodic case restarted an application process')
  Path(env['STAGE853_PROBE_RELEASE']).write_text('resume')
  wait(lambda:process.poll() is not None,40,'post-loss reconnect/lifecycle did not finish')
  result['probe_exit_code']=process.returncode
  if process.returncode:raise RuntimeError('post-loss lifecycle assertion failed')
  wait(lambda:any(r['id']==extra and r['status']=='MATCHING_FAILED' for r in state([extra])['rides']),140,'outstanding no-supply ride did not terminate')
  wait(lambda:redis('HGET','demand:ride:'+extra,'active')!='1',20,'terminal demand remained active')
  result['final']=state([trip,extra]);result['passed']=True
 except Exception as e:
  failure=type(e).__name__+': '+str(e);result['passed']=False;result['failure']=failure
 finally:
  if process is not None and process.poll() is None:
   Path(env['STAGE853_PROBE_RELEASE']).write_text('abort barrier released')
   try:process.wait(timeout=30)
   except subprocess.TimeoutExpired:process.kill();process.wait(timeout=5)
  stop.write_text('stop')
  try:sampler.wait(timeout=20)
  except subprocess.TimeoutExpired:sampler.kill();sampler.wait(timeout=5)
  result['finished_utc']=utc();result['sampler_complete']=json.loads(complete.read_text()) if complete.exists() else None
  (directory/'result.json').write_text(json.dumps(result,indent=2))
 if failure:raise SystemExit(failure)
 if not result['sampler_complete'] or result['sampler_complete'].get('samples',0)<1:raise SystemExit('sampler completion missing')
if __name__=='__main__':main()
