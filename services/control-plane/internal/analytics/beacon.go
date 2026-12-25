package analytics

import (
	"encoding/json"
	"fmt"
)

// RenderBeaconJS returns a tiny (< 2 KB), zero-dependency, cookieless JS beacon
// that tracks SPA route transitions and Core Web Vitals (LCP, INP, CLS, FCP, TTFB).
func RenderBeaconJS(collectURL string, sampleRate float64, vitalsEnabled bool) string {
	if sampleRate < 0.01 {
		sampleRate = 0.01
	}
	if sampleRate > 1.0 {
		sampleRate = 1.0
	}
	urlJSON, _ := json.Marshal(collectURL)
	vitalsFlag := "0"
	if vitalsEnabled {
		vitalsFlag = "1"
	}
	return fmt.Sprintf(`/* PopDeploy Cookieless Edge Analytics Beacon */
(function(){if(typeof window==="undefined"||window.__pdB)return;window.__pdB=1;
var E=%s,S=%.2f,V=%s,lp="",m={},fl=0;if(S<1&&Math.random()>S)return;
function tx(p){try{var b=JSON.stringify(p);if(navigator.sendBeacon&&navigator.sendBeacon(E,new Blob([b],{type:"application/json"})))return;fetch(E,{method:"POST",headers:{"Content-Type":"application/json"},body:b,keepalive:true}).catch(function(){});}catch(_){}}
function pv(){var p=location.pathname||"/";if(p===lp)return;lp=p;tx({type:"pageview",path:p,referrer:document.referrer||""});}
function fv(){if(fl||!V)return;var a=[];for(var k in m)if(Object.prototype.hasOwnProperty.call(m,k))a.push({name:k,value:m[k]});if(!a.length)return;fl=1;tx({type:"vitals",path:location.pathname||"/",vitals:a});}
if(V&&typeof PerformanceObserver!=="undefined"){
try{var n=performance.getEntriesByType&&performance.getEntriesByType("navigation")[0];if(n&&n.responseStart>0)m.TTFB=Math.round(n.responseStart);}catch(_){}
var ob=function(t,f){try{new PerformanceObserver(function(l){f(l.getEntries());}).observe({type:t,buffered:true});}catch(_){}};
ob("largest-contentful-paint",function(e){var x=e[e.length-1];if(x&&x.startTime>=0)m.LCP=Math.round(x.startTime);});
ob("paint",function(e){for(var i=0;i<e.length;i++)if(e[i].name==="first-contentful-paint")m.FCP=Math.round(e[i].startTime);});
var c=0;ob("layout-shift",function(e){for(var i=0;i<e.length;i++)if(!e[i].hadRecentInput)c+=e[i].value||0;m.CLS=Math.round(c*1000)/1000;});
ob("event",function(e){for(var i=0;i<e.length;i++){var d=e[i].duration||0;if(d>(m.INP||0))m.INP=Math.round(d);}});
document.addEventListener("visibilitychange",function(){if(document.visibilityState==="hidden")fv();});
window.addEventListener("pagehide",fv);}
var ps=history.pushState;if(ps)history.pushState=function(){var r=ps.apply(this,arguments);setTimeout(pv,0);return r;};
window.addEventListener("popstate",pv);pv();})();
`, string(urlJSON), sampleRate, vitalsFlag)
}
