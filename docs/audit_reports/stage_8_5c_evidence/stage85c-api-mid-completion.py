"""Actual API SIGKILL while completion waits on a PostgreSQL row lock."""
import argparse,base64,hashlib,hmac,ipaddress,json,os,runpy,subprocess,threading,time,urllib.request,uuid
from pathlib import Path
from datetime import datetime,timezone
p=Path('.tmp/stage85c-api-mid-completion')
def utc():return datetime.now(timezone.utc).isoformat()
def command(args,timeout=20):
 r=subprocess.run(args,capture_output=True,text=True,timeout=timeout)
 if r.returncode:raise RuntimeError('owned command failed: '+args[0])
 return r.stdout.strip()
def sql(q):
 raw=command(['docker','exec','rideforge-readiness-postgres-1','psql','-U','postgres','-d','rideforge','-qAt','-v','ON_ERROR_STOP=1','-c',q])
 if not raw:return None
 if raw in ('t','f'):return raw=='t'
 return json.loads(raw)
def main():
 parser=argparse.ArgumentParser();parser.add_argument('--disposable',action='store_true');a=parser.parse_args()
 if not a.disposable:parser.error('explicit disposable required')
 p.mkdir(exist_ok=False)
 for role in ['postgres','redis','api-1','api-2','worker-1','worker-2']:
  labels=json.loads(command(['docker','inspect','--format','{{json .Config.Labels}}','rideforge-readiness-'+role+'-1']))
  if labels.get('com.docker.compose.project')!='rideforge-readiness':raise RuntimeError('owned fixture missing')
 values=dict(line.split('=',1) for line in Path('.tmp/stage85b.env').read_text().splitlines() if '=' in line)
 env=os.environ.copy();env.update(POSTGRES_TEST_DSN='postgres://postgres:'+values['POSTGRES_PASSWORD']+'@127.0.0.1:25433/rideforge?sslmode=disable',DRIVER_WS_JWT_SECRET=values['DRIVER_WS_JWT_SECRET'],REDIS_TEST_ADDR='127.0.0.1:26380',STAGE84_API1_URL='http://127.0.0.1:28080',STAGE84_API2_URL='http://127.0.0.1:28083',STAGE85B_DISPOSABLE='1',STAGE853_PROBE='1',STAGE85C_LONG_RECOVERY='1',STAGE853_CAPACITY_DIAGNOSTICS='1')
 for key,name in [('STAGE853_PROBE_READY','ready.json'),('STAGE853_PROBE_RELEASE','release'),('STAGE853_PROBE_RESULT','probe.json')]:env[key]=str((p/name).resolve())
 resources=p/'resources.jsonl';stop=p/'sampler.stop';complete=p/'sampler-complete.json'
 helper=runpy.run_path('scripts/stage85c-fault-campaign.py')['last_sample'];started=time.monotonic();last_at=None;last_swap=None;pressure=0
 def guard():
  nonlocal last_at,last_swap,pressure
  sample=helper(resources)
  if sampler.poll() is not None:raise RuntimeError('sampler exited')
  if not sample:
   if time.monotonic()-started>30:raise RuntimeError('sample missing')
   return
  if (datetime.now(timezone.utc)-datetime.fromisoformat(sample['ended_utc'])).total_seconds()>30 or sample['host_generator']['memory_available_bytes']<1073741824 or sample.get('host_disk_free_bytes',0)<5*1024**3 or sample.get('container_oom_killed'):raise RuntimeError('resource guard stopped API fault test')
  vm=sample.get('docker_vm',{})
  if sample['ended_utc']!=last_at and 'pswpin' in vm:
   swap=vm['pswpin']+vm['pswpout'];pressure=pressure+1 if last_swap is not None and swap-last_swap>10240 else 0;last_swap=swap;last_at=sample['ended_utc']
   if pressure>=3:raise RuntimeError('swap guard stopped API fault test')
 def wait(predicate,seconds,message):
  end=time.monotonic()+seconds
  while time.monotonic()<end:
   guard()
   if predicate():return
   time.sleep(.2)
  raise RuntimeError(message)
 sampler=None;cleanup_errors=[];tag='stage85c_api_completion_lock_'+uuid.uuid4().hex
 network=json.loads(command(['docker','inspect','--format','{{json .NetworkSettings.Networks}}','rideforge-readiness-api-1-1']))
 if len(network)!=1:raise RuntimeError('ambiguous API1 network identity')
 api1_ip=str(ipaddress.ip_address(next(iter(network.values()))['IPAddress']))
 process=None;holder=None;holder_pid=None;request_thread=None;result={'started_utc':utc(),'passed':False};failure=None
 def release_lock():
  nonlocal holder_pid
  if holder_pid is not None:
   verified=sql("SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pid="+str(holder_pid)+" AND datname='rideforge' AND query LIKE '%"+tag+"%');")
   pid=holder_pid
   if verified:sql('SELECT pg_cancel_backend('+str(pid)+');')
   end=time.monotonic()+5
   while time.monotonic()<end:
    if not sql("SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pid="+str(pid)+" AND datname='rideforge' AND query LIKE '%"+tag+"%');"):break
    time.sleep(.1)
   else:raise RuntimeError('holder backend remained after cancellation')
   if holder is not None:holder.wait(timeout=5)
   holder_pid=None
 try:
  sampler=subprocess.Popen(['python','scripts/stage85b-resource-sampler.py','--project','rideforge-readiness','--result',str(resources),'--stop-file',str(stop),'--completion-file',str(complete),'--seconds','220','--interval','5'],env=env,stdout=(p/'sampler.log').open('x'),stderr=(p/'sampler.err').open('x'))
  wait(lambda:helper(resources) is not None,30,'initial fresh resource sample missing')
  process=subprocess.Popen([str(Path('.tmp/stage85c-final.test.exe').resolve()),'-test.v','-test.timeout=4m','-test.run=^TestStage853LifecycleProbe$'],env=env,stdout=(p/'probe.log').open('x'),stderr=(p/'probe.err').open('x'))
  wait(lambda:(p/'ready.json').exists(),60,'STARTED barrier missing')
  ids=json.loads((p/'ready.json').read_text());ride=str(uuid.UUID(ids['ride_id']));driver=str(uuid.UUID(ids['driver_id']))
  def state():return sql("SELECT json_build_object('status',status,'version',version,'driver_status',(SELECT status FROM drivers WHERE id=driver_id),'completions',(SELECT count(*) FROM outbox_events WHERE aggregate_id=r.id AND event_type='ride.completed')) FROM rides r WHERE id='"+ride+"';")
  result['before']=state();assert result['before']['status']=='STARTED' and result['before']['driver_status']=='BUSY'
  query="BEGIN; SELECT id FROM rides WHERE id='"+ride+"' FOR UPDATE; SELECT pg_sleep(75) /* "+tag+" */; COMMIT;"
  holder=subprocess.Popen(['docker','exec','rideforge-readiness-postgres-1','psql','-U','postgres','-d','rideforge','-qAt','-v','ON_ERROR_STOP=1','-c',query],stdout=(p/'holder.log').open('x'),stderr=(p/'holder.err').open('x'))
  def locked():
   nonlocal holder_pid
   holder_pid=sql("SELECT pid FROM pg_stat_activity WHERE datname='rideforge' AND query LIKE '%"+tag+"%' AND wait_event='PgSleep' LIMIT 1;")
   return isinstance(holder_pid,int)
  wait(locked,5,'row lock not established')
  def enc(b):return base64.urlsafe_b64encode(b).decode().rstrip('=')
  unsigned=enc(b'{"alg":"HS256","typ":"JWT"}')+'.'+enc(json.dumps({'sub':driver,'aud':'rideforge-driver-lifecycle','exp':int(time.time())+60}).encode())
  token=unsigned+'.'+enc(hmac.new(values['DRIVER_WS_JWT_SECRET'].encode(),unsigned.encode(),hashlib.sha256).digest())
  response={}
  def request():
   try:
    req=urllib.request.Request('http://127.0.0.1:28080/driver/rides/complete',json.dumps({'ride_id':ride}).encode(),{'Content-Type':'application/json','Authorization':'Bearer '+token},method='POST')
    with urllib.request.urlopen(req,timeout=12) as reply:response['status']=reply.status
   except Exception as e:response['error_type']=type(e).__name__
  request_thread=threading.Thread(target=request);request_thread.start()
  wait(lambda:sql("SELECT EXISTS(SELECT 1 FROM pg_stat_activity w WHERE datname='rideforge' AND wait_event_type='Lock' AND client_addr=inet '"+api1_ip+"' AND "+str(holder_pid)+"=ANY(pg_blocking_pids(w.pid)) AND query ILIKE '%rides%');"),5,'API1 completion did not reach the verified holder lock')
  result['blocked_completion_observed_utc']=utc();result['kill_started_utc']=utc()
  command(['docker','kill','--signal','KILL','rideforge-readiness-api-1-1']);result['kill_finished_utc']=utc()
  request_thread.join(timeout=15)
  if request_thread.is_alive() or response.get('status')==200:raise RuntimeError('killed blocked request fabricated success')
  result['interrupted_client']=response;result['after_kill']=state()
  if result['after_kill']!=result['before']:raise RuntimeError('blocked killed completion changed durable state')
  release_lock();result['holder_released_utc']=utc();result['holder_exit_code']=holder.returncode
  command(['docker','start','rideforge-readiness-api-1-1'])
  def ready():
   try:
    with urllib.request.urlopen('http://127.0.0.1:28082/readyz',timeout=1) as reply:return reply.status==200
   except Exception:return False
  wait(ready,30,'API1 did not recover')
  (p/'release').write_text('resume through healthy API2')
  wait(lambda:process.poll() is not None,45,'client resumption did not finish')
  if process.returncode:raise RuntimeError('lifecycle recovery probe failed')
  result['after_replay']=state()
  if result['after_replay']['status']!='COMPLETED' or result['after_replay']['completions']!=1:raise RuntimeError('replay produced wrong completion')
  result['passed']=True
 except Exception as e:failure=type(e).__name__+': '+str(e);result['failure']=failure
 finally:
  def cleanup(label,action):
   try:action()
   except Exception as e:cleanup_errors.append({'resource':label,'error_type':type(e).__name__})
  cleanup('holder_cancel',release_lock)
  cleanup('api1_restore',lambda:command(['docker','start','rideforge-readiness-api-1-1']))
  if process is not None and process.poll() is None:
   cleanup('probe_release',lambda:(p/'release').write_text('release abort'))
   try:process.wait(timeout=30)
   except subprocess.TimeoutExpired:
    cleanup('probe_kill',process.kill);cleanup('probe_join',lambda:process.wait(timeout=5))
  if holder is not None:
   try:holder.wait(timeout=5)
   except subprocess.TimeoutExpired:
    cleanup('holder_terminate',holder.terminate);cleanup('holder_join',lambda:holder.wait(timeout=5))
  if request_thread is not None:
   cleanup('request_join',lambda:request_thread.join(timeout=15))
   if request_thread.is_alive():cleanup_errors.append({'resource':'request','error_type':'thread_not_joined'})
  cleanup('sampler_stop',lambda:stop.write_text('stop'))
  if sampler is not None:
   try:sampler.wait(timeout=20)
   except subprocess.TimeoutExpired:
    cleanup('sampler_kill',sampler.kill);cleanup('sampler_join',lambda:sampler.wait(timeout=5))
  result['finished_utc']=utc();result['sampler_complete']=None
  try:
   if complete.exists():result['sampler_complete']=json.loads(complete.read_text())
  except (OSError,ValueError):cleanup_errors.append({'resource':'sampler','error_type':'completion_invalid'})
  if not result['sampler_complete']:cleanup_errors.append({'resource':'sampler','error_type':'completion_missing'})
  result['cleanup_errors']=cleanup_errors
  if cleanup_errors:result['passed']=False;failure=failure or 'cleanup did not complete safely'
  (p/'result.json').write_text(json.dumps(result,indent=2))
 print(json.dumps({'passed':result['passed'],'failure':failure}))
 if failure:raise SystemExit(failure)
if __name__=='__main__':main()
