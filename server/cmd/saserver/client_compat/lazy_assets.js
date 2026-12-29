// The shipped client caches null while a chunk or texture is loading.
// Keep that entry pending through retries so a frame cannot start a second copy.
async function loadAssetPart(assets, key, request) {
  if (!assets.lazy) return request();
  const priority = assets.mapPriority ?? 2;
  for (const delay of [0, 1000, 3000]) {
    if (delay) await new Promise(resolve => setTimeout(resolve, delay));
    try {
      return await assets.queue.run(key, priority, () => request(AbortSignal.timeout?.(60000)));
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

function loadAssetJSON(assets, url, key = url) {
  return loadAssetPart(assets, key, async signal => {
    const response = await fetch(url, {signal});
    if (url.includes("/anim/") && !response.ok) throw response;
    if (!response.ok) throw new Error(url + ": " + response.status);
    return response.json();
  });
}

// Batch a frame's requests before selecting work. A later visible tile may
// share an atlas with a sprite that was queued earlier at normal priority.
class AssetQueue {
  waiting = new Map();
  active = 0;

  promote(key, priority) {
    const job = this.waiting.get(key);
    if (job) job.priority = Math.min(job.priority, priority);
  }

  run(key, priority, request) {
    return new Promise((resolve, reject) => {
      this.waiting.set(key, {priority, request, resolve, reject});
      queueMicrotask(() => this.pump());
    });
  }

  pump() {
    while (this.active < 3 && this.waiting.size) {
      let best;
      for (const entry of this.waiting) {
        if (!best || entry[1].priority < best[1].priority) best = entry;
      }
      const [key, job] = best;
      this.waiting.delete(key);
      this.active++;
      Promise.resolve().then(job.request).then(job.resolve, job.reject).finally(() => {
        this.active--;
        this.pump();
      });
    }
  }
}

// The shipped client keeps the empty slot of a failed page, so everyone using
// that art stays invisible until a refresh. Free the slot after a pause; the
// next frame that needs the page asks for it again.
function loadAtlas(assets, set, page, key) {
  const url = assets.pageUrl(set, page);
  const slot = assets.pages.get(key);
  const misses = assets.pageMisses ??= new Map();
  return loadAssetPart(assets, key, signal => assets.renderer.loadTexture(url, set === 0, signal)).then(texture => {
    misses.delete(key);
    return texture;
  }, error => {
    const count = misses.get(key) ?? 0;
    misses.set(key, count + 1);
    setTimeout(() => {
      if (assets.pages.get(key) === slot) assets.pages.delete(key);
    }, Math.min(2000 * 2 ** count, 60000));
    throw error;
  });
}
