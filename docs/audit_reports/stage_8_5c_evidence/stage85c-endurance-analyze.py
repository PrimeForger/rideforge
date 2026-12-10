import json,runpy,re,math
from pathlib import Path
from datetime import datetime,timezone,timedelta
base=Path('.tmp/stage85c-endurance')
raw=json.loads((base/'stage_8_5b_3_readiness_capacity_raw.json').read_bytes())
helper=runpy.run_path('scripts/stage853-readiness-analyze.py')
dist=helper['distribution'];pct=helper['helpers']['api']['percentile']
start=datetime.fromisoformat(raw['measured_start_utc'].replace('Z','+00:00'));end=datetime.fromisoformat(raw['measured_end_utc'].replace('Z','+00:00'))
def dt(s):return datetime.fromisoformat(s.replace('Z','+00:00'))
def distribution(xs):
 d=dist(xs);d['p99']=pct(xs,.99);return d
out={'method':'Direct saved observations; empirical linear-interpolated p99, one local trial. Ride windows reconstructed from saved index/rate plus observed schedule slip. No component percentiles added.','measured_start_utc':raw['measured_start_utc'],'measured_end_utc':raw['measured_end_utc'],'measured_seconds':(end-start).total_seconds(),'interrupted':raw['interrupted'],'offer_ms':distribution([r['request_to_offer_ms'] for r in raw['rides'] if r['assigned']]),'request_to_assignment_observation_ms':distribution([r['request_to_assignment_observation_ms'] for r in raw['rides'] if r['assigned']]),'observations_total':len(raw['all_request_observations']),'measured_observations':len(raw['request_observations']),'observation_drops':raw['observation_drops'],'gps_slot_misses':raw['gps_slot_misses'],'gps_overdue_misses':raw['gps_overdue_misses'],'gps_slot_waits':raw['gps_slot_waits'],'eligibility_censored':sum(r['eligibility_censored_by_reassignment'] for r in raw['rides']),'windows':{}}
for index,name in enumerate(['early_20min','middle_20min','late_20min']):
 lo=index*1200;hi=(index+1)*1200
 rides=[r for r in raw['rides'] if lo<=r['index']*60/raw['config']['ride_rate_per_min']+r['schedule_slip_ms']/1000<hi]
 observations=[x for x in raw['request_observations'] if lo<=(dt(x['started_utc'])-start).total_seconds()<hi]
 out['windows'][name]={'rides':len(rides),'completed':sum(r['completed'] for r in rides),'offer_ms':distribution([r['request_to_offer_ms'] for r in rides if r['assigned']]),'interfaces':{}}
 for kind in sorted({x['kind'] for x in observations}):
  xs=[x for x in observations if x['kind']==kind];good=[x for x in xs if 200<=x['http_status']<300]
  out['windows'][name]['interfaces'][kind]={'n':len(xs),'successes':len(good),'latency_ms':distribution([x['latency_ms'] for x in good]),'failed':len(xs)-len(good)}
resources=[json.loads(x) for x in (base/'stage_8_5b_3_readiness_capacity_resources.jsonl').read_text().splitlines()]
measured=[x for x in resources if start<=dt(x['started_utc'])<=end]
out['safety']={'samples_all':len(resources),'measured_samples':len(measured),'minimum_available_memory_bytes':min(x['host_generator']['memory_available_bytes'] for x in resources),'minimum_disk_free_bytes':min(x['host_disk_free_bytes'] for x in resources),'container_oom_observed':any(x['container_oom_killed'] for x in resources),'maximum_collection_seconds':max(x['collection_seconds'] for x in resources)}
out['periodic_recovery_counter_observations']={}
for role in ['worker1','worker2']:
 a=measured[0]['roles'][role];b=measured[-1]['roles'][role]
 out['periodic_recovery_counter_observations'][role]={k:b[k]-a.get(k,0) for k in b if k.endswith('_total') and any(x in k for x in ['recovery','reconciliation'])}
growth=[json.loads(s) for s in Path('.tmp/stage85c-growth-endurance.jsonl').read_text().splitlines()]
good=[g for g in growth if 'stdout' in g.get('postgres',{}) and start<=dt(g['started_utc'])<=end]
out['growth_error_samples']=sum('stdout' not in g.get('postgres',{}) for g in growth)
out['persistent_growth_snapshots']=[]
for label,seconds in [('early',120),('middle',1800),('late',3540)]:
 g=min(good,key=lambda g:abs((dt(g['started_utc'])-start).total_seconds()-seconds))
 out['persistent_growth_snapshots'].append({'window':label,'utc':g['started_utc'],'relative_seconds':(dt(g['started_utc'])-start).total_seconds(),'postgres':json.loads(g['postgres']['stdout']),'broker_data_kib':int(g['broker_data_kib']['stdout'].split()[0]) if 'stdout' in g.get('broker_data_kib',{}) else None})
metrics=[json.loads(s) for s in Path('.tmp/stage85c-endurance-metrics.jsonl').read_text().splitlines()]
out['runtime_snapshots']=[]
names=['go_goroutines','go_memstats_heap_alloc_bytes','go_memstats_alloc_bytes_total','process_resident_memory_bytes','go_memstats_num_gc','go_gc_duration_seconds_sum','process_cpu_seconds_total']
for label,seconds in [('early',120),('middle',1800),('late',3540)]:
 item=min(metrics,key=lambda g:abs((dt(g['utc'])-start).total_seconds()-seconds))
 roles={}
 for role,body in item['roles'].items():
  if not isinstance(body,str):roles[role]=body;continue
  roles[role]={key:float(m.group(1)) for key in names if (m:=re.search('(?m)^'+key+r' ([0-9.eE+\-]+)$',body))}
 out['runtime_snapshots'].append({'window':label,'utc':item['utc'],'relative_seconds':(dt(item['utc'])-start).total_seconds(),'roles':roles})
(base/'extended-summary.json').write_text(json.dumps(out,indent=2,allow_nan=False))
print(json.dumps({k:out[k] for k in ['measured_seconds','interrupted','offer_ms','request_to_assignment_observation_ms','observations_total','measured_observations','observation_drops','gps_slot_misses','gps_overdue_misses','gps_slot_waits','eligibility_censored','safety']},indent=2))
