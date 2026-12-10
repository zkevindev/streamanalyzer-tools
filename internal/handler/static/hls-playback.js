'use strict';

// Pinned to hls.js 1.7.5 public events, Part/Fragment.stats and Hls getters.
// Store no URL, request headers, callback payload, query string or networkDetails.
class HLSPlaybackRecorder {
    constructor(startClock) {
        this.startClock = startClock;
        this.loads = [];
        this.samples = [];
        this.dropped = 0;
        this.attempts = new WeakMap();
    }

    clock(value, now) {
        if (!Number.isFinite(value) || value <= 0) return undefined; // LoadStats uses 0 for absent milestones.
        const ms = Math.round(value - this.startClock);
        return ms >= 0 && ms <= now ? ms : undefined;
    }

    loaded({frag, part}, now) {
        if (!frag || frag.bitrateTest || !['main', 'audio'].includes(frag.type) ||
            !Number.isSafeInteger(frag.sn) || frag.sn < 0 || !HLSPlaybackRecorder.index(frag.level) ||
            (part && !HLSPlaybackRecorder.index(part.index))) return;
        // Fragment.stats.loading.first accumulates later part waits: never substitute it for part.stats.
        const stats = part ? part.stats : frag.stats;
        if (!stats || this.attempts.has(stats) || stats.aborted || !Number.isSafeInteger(stats.loaded) || stats.loaded <= 0 || stats.loaded > 2 ** 40) return;
        const start = this.clock(stats.loading?.start, now), end = this.clock(stats.loading?.end, now);
        if (start === undefined || end === undefined || end < start) return;
        if (this.loads.length >= 192) {
            this.attempts.set(stats, -1);
            this.dropped = Math.min(1e9, this.dropped + 1);
            return;
        }
        const first = this.clock(stats.loading.first, now);
        const row = {track: frag.type, sn: frag.sn, level: frag.level, start_ms: start, end_ms: end, bytes: stats.loaded};
        if (first >= start && first <= end) row.first_ms = first;
        if (part) row.part = part.index;
        this.attempts.set(stats, this.loads.length);
        this.loads.push(row);
    }

    buffered({frag, part}, now) {
        const stats = part ? part.stats : frag?.stats;
        const i = stats && this.attempts.get(stats);
        if (i === undefined || i < 0) return;
        const load = this.loads[i];
        if (load.pipeline) return;
        const end = this.clock(stats.buffering?.end, now);
        if (end === undefined || end < load.start_ms) return;
        const stage = {buffer_end_ms: end};
        for (const [key, value] of [['parse_start_ms', stats.parsing?.start], ['parse_end_ms', stats.parsing?.end], ['buffer_start_ms', stats.buffering?.start]]) {
            const at = this.clock(value, now);
            if (at >= load.start_ms && at <= end) stage[key] = at;
        }
        if (stage.parse_start_ms > stage.parse_end_ms) delete stage.parse_start_ms;
        // A queued earlier heartbeat must not see this later completion mutate its contents.
        this.loads[i] = {...load, pipeline: stage};
    }

    static index(v) { return Number.isSafeInteger(v) && v >= 0 && v <= 65535; }

    sample(player, video, now) {
        const details = player.latestLevelDetails;
        if (typeof details?.live !== 'boolean' || this.samples.length >= 180 || now - (this.samples.at(-1)?.at_ms ?? -2000) < 2000) return;
        const s = {at_ms: now, mode: details.live ? 'live' : 'vod'};
        const positive = (key, v, max) => {const n = Math.round(v); if (Number.isFinite(v) && n > 0 && n <= max) s[key] = n;};
        const level = player.currentLevel; // currently played, unlike frag.level or nextLoadLevel.
        if (HLSPlaybackRecorder.index(level)) {
            s.playing_level = level;
            // bitrate can be inferred from downloaded bytes on a direct media playlist: use declared BANDWIDTH only.
            positive('variant_bps', Number(player.levels?.[level]?.attrs?.BANDWIDTH), 2 ** 44);
        }
        positive('estimate_bps', player.bandwidthEstimate, 2 ** 44); // may initially be the estimator's configured seed
        if (details.live) {
            if (video.readyState >= 2 && video.currentTime > 0) positive('latency_ms', player.latency * 1000, 2 ** 43);
            positive('target_ms', player.targetLatency * 1000, 2 ** 43);
        }
        this.samples.push(s);
    }

    snapshot() { return {library:'1.7.5', loads:this.loads.slice(), samples:this.samples.slice(), dropped:this.dropped}; }
}
