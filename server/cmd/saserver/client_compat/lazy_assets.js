// The shipped client caches null while a chunk or texture is loading.
// Keep that entry pending through retries so a frame cannot start a second copy.
async function loadAssetPart(lazy, request) {
  if (!lazy) return request();
  for (const delay of [0, 1000, 3000]) {
    if (delay) await new Promise(resolve => setTimeout(resolve, delay));
    try {
      return await request(AbortSignal.timeout?.(60000));
    } catch (error) {
      // Some battle effects intentionally probe an optional animation.
      if (error instanceof Response && [404, 410].includes(error.status)) throw error;
      if (delay !== 3000) continue;
      if (!document.getElementById("asset-reload")) {
        const link = document.createElement("a");
        const url = new URL(location.href);
        url.searchParams.set("index", "full");
        link.id = "asset-reload";
        link.href = url.href;
        link.textContent = "资源加载失败，点此重新加载完整版";
        link.style.cssText = "position:fixed;top:8px;left:8px;z-index:2147483647;background:#182330;color:white;padding:10px";
        document.body.append(link);
      }
      throw error;
    }
  }
}

function loadAssetJSON(lazy, url) {
  return loadAssetPart(lazy, async signal => {
    const response = await fetch(url, {signal});
    if (url.includes("/anim/") && !response.ok) throw response;
    if (!response.ok) throw new Error(url + ": " + response.status);
    return response.json();
  });
}
