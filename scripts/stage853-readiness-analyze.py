#!/usr/bin/env python3
"""Describe one lifecycle readiness trial; never pool with dispatch-only data."""
import argparse
from collections import Counter
from pathlib import Path
import json
import runpy

helpers=runpy.run_path(str(Path(__file__).with_name('stage85b-acceptance-analyze.py')))
distribution=helpers['distribution']

def assignment_total_summary(rides):
    assigned=[r for r in rides if r.get('assigned')]
    observed=[r['request_to_assignment_observation_ms'] for r in assigned if 'request_to_assignment_observation_ms' in r]
    return {'latency_ms':distribution(observed),'missing_assigned_observations':len(assigned)-len(observed)}

def summarize(raw,resources=None):
    begin,end=helpers['date'](raw['measured_start_utc']),helpers['date'](raw['measured_end_utc'])
    seconds=(end-begin).total_seconds()
    observations=raw['request_observations']
    interfaces={}
    for kind in sorted({x['kind'] for x in observations}):
        values=[x for x in observations if x['kind']==kind]
        good=[x for x in values if 200<=x['http_status']<300]
        interfaces[kind]={'attempts':len(values),'successes':len(good),'successes_per_second':len(good)/seconds,'successful_latency_ms':distribution([x['latency_ms'] for x in good]),'failures':dict(Counter(x.get('error_category','unclassified') for x in values if not 200<=x['http_status']<300)),'schedule_slip_ms':distribution([x.get('schedule_slip_ms',0) for x in values])}
    rides=raw['rides']
    result={k:raw[k] for k in ('kind','config','expected_occupied_drivers','setup_ms','setup_workers','setup_failures','command_workers','gps_workers','gps_burst','drain_ms','requested','assigned','arrivals','starts','completed','unique_drivers_used','reused_drivers','max_rides_per_driver','missed_ride_schedules','missed_gps_schedules','observation_drops','failures')}
    result.update(measured_seconds=seconds,completed_per_minute=raw['completed']/(seconds+raw['drain_ms']/1000)*60,completed_arrival_cohort_per_minute=raw['completed']/seconds*60,interfaces=interfaces,offer_ms=distribution([r['request_to_offer_ms'] for r in rides if r['assigned']]),ack_write_ms=distribution([r['offer_to_ack_ms'] for r in rides if r['assigned']]),assignment_observation_ms=distribution([r['acceptance_to_assignment_observation_ms'] for r in rides if r['assigned']]),completion_to_eligible_ms=distribution([r['completion_to_eligible_ms'] for r in rides if r.get('eligibility_observed') and not r.get('eligibility_censored_by_reassignment')]),generator=raw['generator_after'])
    result['stage_snapshots']={key:distribution([x.get(key) for x in raw['driver_snapshots']]) for key in ('available_intent','busy','assigned','arrived','started','websockets','outstanding','queue')}
    for prefix in ('postgres_pool_wait_count','kafka_consumer_retries_total','kafka_consumer_dlq_publications_total'):
        result[prefix+'_delta']=None if helpers['api']['counter_reset_roles'](raw) else sum(v-raw['metrics_before'].get(role,{}).get(k,0) for role,metrics in raw['metrics_after'].items() for k,v in metrics.items() if k.startswith(prefix))
    if resources:result['resources']=helpers['resource_summary'](resources,raw,project='rideforge-readiness')
    result['request_to_assignment_observation']=assignment_total_summary(rides)
    result['scope']=raw['kind']+' synthetic workload; not production capacity. SQL-observed assignment and eligibility include polling. Resource maxima are sampled.'
    return result

def main():
    p=argparse.ArgumentParser();p.add_argument('raw',type=Path);p.add_argument('--resources',type=Path);p.add_argument('--output',type=Path,required=True);a=p.parse_args()
    result=summarize(json.loads(a.raw.read_text(encoding='utf-8-sig')),a.resources)
    a.output.write_text(json.dumps(result,indent=2,allow_nan=False)+'\n',encoding='utf-8')
    print(json.dumps({k:result[k] for k in ('requested','assigned','completed','reused_drivers','offer_ms','failures')}))

if __name__=='__main__':main()
