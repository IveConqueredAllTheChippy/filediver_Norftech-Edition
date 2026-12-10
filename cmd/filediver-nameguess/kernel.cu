// gpuguess kernel: enumerates candidate names part by part (mixed radix, last part fastest),
// hashes each with MurmurHash64A (seed 0) and reports the candidates whose hash is a target.
// Compiled to PTX/cubin in the cloud; the Windows program loads it through the NVIDIA driver.
#if defined(__clang__) && defined(__CUDA__) && !defined(__CUDACC__)
// clang without CUDA headers (used to build the older PTX): define what the kernel needs
#define __CUDACC__ 1
#define __device__ __attribute__((device))
#define __global__ __attribute__((global))
#define __shared__ __attribute__((shared))
#define __forceinline__ __attribute__((always_inline))
#define __syncthreads() __syncthreads_clang()
__device__ static inline void __syncthreads_clang(void) { __nvvm_barrier_sync(0); }
#define threadIdx_x __nvvm_read_ptx_sreg_tid_x()
#define blockIdx_x __nvvm_read_ptx_sreg_ctaid_x()
#define blockDim_x __nvvm_read_ptx_sreg_ntid_x()
#define __ldg(p) (*(p))
#define atomicAdd(p, v) __nvvm_atom_add_gen_i((int *)(p), (int)(v))
#else
#define threadIdx_x threadIdx.x
#define blockIdx_x blockIdx.x
#define blockDim_x blockDim.x
#endif
#ifdef __CUDACC__
#define DEV __device__ __forceinline__
#define LDG(p) __ldg(p)
typedef unsigned long long u64;
typedef unsigned int u32;
typedef unsigned char u8;
#else
#include <stdint.h>
#define DEV static inline
#define LDG(p) (*(p))
typedef uint64_t u64;
typedef uint32_t u32;
typedef uint8_t u8;
#endif

#define MAXP 8
#define MM 0xc6a4a7935bd1e995ULL

struct Part {
	u32 entOff; // first entry of this part in ents
	u32 n;      // number of entries
};

// ents[i] = pool offset << 8 | length

DEV u64 mix(u64 h, u64 k) {
	k *= MM;
	k ^= k >> 47;
	k *= MM;
	h ^= k;
	h *= MM;
	return h;
}

// hashCand hashes the candidate made of entry d[p] of every part. Every entry starts on an
// 8-byte boundary in the pool and is zero-padded to a multiple of 8, so words are appended
// 8 bytes at a time.
DEV u64 hashCand(const u8 *pool, const u32 *ents, const struct Part *parts, int np, const u32 *d, u32 len) {
	u64 h = (u64)len * MM;
	u64 acc = 0;
	u32 nb = 0;
	for (int p = 0; p < np; p++) {
		u32 e = LDG(&ents[parts[p].entOff + d[p]]);
		const u64 *w = (const u64 *)(pool + (e >> 8));
		u32 l = e & 255;
		while (l) {
			u64 c = LDG(w++);
			u32 L = l < 8 ? l : 8;
			l -= L;
			acc |= c << (8 * nb);
			u32 t = nb + L;
			if (t >= 8) {
				h = mix(h, acc);
				t -= 8;
				acc = t ? c >> (8 * (L - t)) : 0;
			}
			nb = t;
		}
	}
	if (nb) {
		h ^= acc;
		h *= MM;
	}
	h ^= h >> 47;
	h *= MM;
	h ^= h >> 47;
	return h;
}

// hashFnv is the 32-bit FNV-1 hash of the candidate (Wwise ids).
DEV u64 hashFnv(const u8 *pool, const u32 *ents, const struct Part *parts, int np, const u32 *d) {
	u32 h = 2166136261u;
	for (int p = 0; p < np; p++) {
		u32 e = LDG(&ents[parts[p].entOff + d[p]]);
		const u8 *c = pool + (e >> 8);
		u32 l = e & 255;
		for (u32 i = 0; i < l; i++) {
			h *= 16777619u;
			h ^= LDG(&c[i]);
		}
	}
	return (u64)h;
}

DEV int isTarget(u64 h, const u32 *bitmap, u64 bmask, const u64 *sorted, u32 nsorted) {
	u64 bi = h & bmask;
	if (!(LDG(&bitmap[bi >> 5]) & (1u << (bi & 31))))
		return 0;
	u32 lo = 0, hi = nsorted;
	while (lo < hi) {
		u32 mid = (lo + hi) >> 1;
		u64 v = LDG(&sorted[mid]);
		if (v < h)
			lo = mid + 1;
		else
			hi = mid;
	}
	return lo < nsorted && LDG(&sorted[lo]) == h;
}

DEV u32 entLen(const u32 *ents, const struct Part *parts, int p, u32 i) {
	return LDG(&ents[parts[p].entOff + i]) & 255;
}

// runRange checks candidates first .. first+count-1 (count may cross part boundaries).
DEV void runRange(const u8 *pool, const u32 *ents, const struct Part *parts, int np,
	u64 first, u32 count, u64 total,
	const u32 *bitmap, u64 bmask, const u64 *sorted, u32 nsorted,
	u64 *out, u32 *outCount, u32 outCap, int mode) {
	if (first >= total)
		return;
	if (first + count > total)
		count = (u32)(total - first);
	u32 d[MAXP], ln[MAXP];
	u64 r = first;
	u32 len = 0;
	for (int p = np - 1; p >= 0; p--) {
		u32 n = parts[p].n;
		d[p] = (u32)(r % n);
		r /= n;
		ln[p] = entLen(ents, parts, p, d[p]);
		len += ln[p];
	}
	for (u32 j = 0; j < count; j++) {
		// mode 0: MurmurHash64A, 1: its upper 32 bits (thin hash), 2: FNV-1 32-bit (Wwise)
		u64 h = mode == 2 ? hashFnv(pool, ents, parts, np, d) : hashCand(pool, ents, parts, np, d, len);
		if (mode == 1)
			h >>= 32;
		if (isTarget(h, bitmap, bmask, sorted, nsorted)) {
#ifdef __CUDACC__
			u32 k = atomicAdd(outCount, 1u);
#else
			u32 k = (*outCount)++;
#endif
			if (k < outCap)
				out[k] = first + j;
		}
		// next candidate
		for (int p = np - 1; p >= 0; p--) {
			len -= ln[p];
			if (++d[p] < parts[p].n) {
				ln[p] = entLen(ents, parts, p, d[p]);
				len += ln[p];
				break;
			}
			d[p] = 0;
			ln[p] = entLen(ents, parts, p, 0);
			len += ln[p];
		}
	}
}

#ifdef __CUDACC__
extern "C" __global__ void guess(const u8 *pool, const u32 *ents, const struct Part *gparts, int np,
	u64 start, u32 perThread, u64 total,
	const u32 *bitmap, u64 bmask, const u64 *sorted, u32 nsorted,
	u64 *out, u32 *outCount, u32 outCap, int mode) {
	__shared__ struct Part parts[MAXP];
	if (threadIdx_x < MAXP && threadIdx_x < (u32)np)
		parts[threadIdx_x] = gparts[threadIdx_x];
	__syncthreads();
	u64 t = (u64)blockIdx_x * blockDim_x + threadIdx_x;
	runRange(pool, ents, parts, np, start + t * perThread, perThread, total, bitmap, bmask, sorted, nsorted, out, outCount, outCap, mode);
}
#endif
