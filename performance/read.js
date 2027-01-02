// All targets must be loopback addresses of the disposable KnowFlow test.
import http from "k6/http";
import { sleep } from "k6";
import { Trend, Rate, Counter } from "k6/metrics";
const urls = __ENV.KF_ADDRS.split(",");
if (!urls.every(a => /^127\.0\.0\.1:\d+$/.test(a))) throw Error("local test required");
const words = JSON.parse(__ENV.KF_WORDS);
const durations = ["detail","feed","search"].map(name => new Trend(name,true));
const errors = new Rate("unexpected");
const limits = new Counter("rate_limited");
const success = new Counter("completed");
export const options = {
  vus: Number(__ENV.KF_VUS), duration: __ENV.KF_DURATION,
  summaryTrendStats:["med","p(95)","p(99)","count"],
  thresholds:{detail:["p(95)<=300","p(99)<=800"],feed:["p(95)<=300","p(99)<=800"],search:["p(95)<=500"],unexpected:["rate<0.01"]},
};
export default function(){
 const n=__VU-1+__ITER*Number(__ENV.KF_VUS);
 const i=n%3;
 const path=["articles/10000","feed/latest","search?q="+encodeURIComponent(words[Math.floor(n/3)%words.length])][i];
 const response=http.get("http://"+urls[n%urls.length]+"/api/v1/"+path,{timeout:"5s",tags:{name:["detail","feed","search"][i]}});
 let ok=false;
 if(response.status===200){
   const data=response.json();
   ok=i===0?data.id==="10000":data.items.length>0;
 }
 errors.add(!ok);limits.add(response.status===429?1:0);success.add(ok?1:0);
 durations[i].add(response.timings.duration);
 sleep(Number(__ENV.KF_PAUSE));
}
export function handleSummary(data){
 const values={};
 for(const k of ["detail","feed","search","unexpected","rate_limited","completed","http_reqs"]){
   values[k]=data.metrics[k]?.values;
 }
 return {[__ENV.KF_REPORT]:JSON.stringify(values)};
}
