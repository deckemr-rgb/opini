(() => {
 const el = document.getElementById("graf-jaringan");
 if (!el) return;
 try {
  const data = JSON.parse(el.dataset.network);
  const graph = new graphology.MultiDirectedGraph();
  const groups = new Map();
  for (const node of data.Nodes) {
    if (!groups.has(node.Community)) groups.set(node.Community, []);
    groups.get(node.Community).push(node);
  }
  [...groups.values()].forEach((members, i) => {
    const theta = i * 2 * Math.PI / groups.size;
    const radius = Math.min(.82, 1.2 / Math.sqrt(groups.size));
    members.forEach((n, j) => {
      const a = j * 2 * Math.PI / members.length;
      graph.addNode(n.ID, {label:n.Label, x:2*Math.cos(theta)+radius*Math.cos(a), y:2*Math.sin(theta)+radius*Math.sin(a), size:Math.min(16,4+Math.sqrt(n.Rank*data.Nodes.length)*2), color:n.Signal?"#9333ea":n.Kind==="tagar"?"#0f766e":"#c2410c"});
    });
  });
  for (const e of data.Edges) graph.addEdge(e.Source,e.Target,{label:e.Kind,size:Math.min(5,1+Math.log(e.Weight)),color:"#94a3b8"});
  const labels = () => ({color:document.documentElement.classList.contains("dark")?"#e2e8f0":"#1e293b"});
  const renderer = new Sigma(graph,el,{renderEdgeLabels:false,labelRenderedSizeThreshold:6,labelColor:labels()});
  const themeObserver = new MutationObserver(() => renderer.setSetting("labelColor",labels()));
  themeObserver.observe(document.documentElement,{attributes:true,attributeFilter:["class"]});
  window.addEventListener("pagehide",() => themeObserver.disconnect(),{once:true});
  el.dataset.ready="true";
 } catch (_) { el.textContent="Graf visual tidak tersedia pada peramban ini. Gunakan tabel simpul atau unduh GEXF."; }
})();
