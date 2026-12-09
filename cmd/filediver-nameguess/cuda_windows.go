// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

//go:build windows

package main

import (
	_ "embed"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

// The kernel, built in the cloud from kernel.cu: a ready binary for RTX 40xx (sm_89) and
// PTX (ISA 6.4) that the NVIDIA driver compiles for any card from RTX 20xx on.
//
//go:embed kernel_sm89.cubin
var kernelCubin []byte

//go:embed kernel_sm75.ptx
var kernelPTX []byte

type winCUDA struct {
	dll  *syscall.LazyDLL
	ctx  uintptr
	mod  uintptr
	fn   uintptr
	name string
}

func (c *winCUDA) call(fn string, a ...uintptr) error {
	r, _, _ := c.dll.NewProc(fn).Call(a...)
	if r == 0 {
		return nil
	}
	var s *byte
	msg := ""
	if c.dll.NewProc("cuGetErrorString").Find() == nil {
		c.dll.NewProc("cuGetErrorString").Call(r, uintptr(unsafe.Pointer(&s)))
		if s != nil {
			msg = cString(s)
		}
	}
	return fmt.Errorf("%s failed: CUDA error %d %s", fn, r, msg)
}

func cString(p *byte) string {
	var b []byte
	for q := unsafe.Pointer(p); *(*byte)(q) != 0; q = unsafe.Add(q, 1) {
		b = append(b, *(*byte)(q))
	}
	return string(b)
}

func openCUDA() (cudaAPI, error) {
	c := &winCUDA{dll: syscall.NewLazyDLL("nvcuda.dll")}
	if err := c.dll.Load(); err != nil {
		return nil, fmt.Errorf("NVIDIA driver (nvcuda.dll) not found: %v", err)
	}
	if err := c.call("cuInit", 0); err != nil {
		return nil, err
	}
	var dev int32
	if err := c.call("cuDeviceGet", uintptr(unsafe.Pointer(&dev)), 0); err != nil {
		return nil, err
	}
	nb := make([]byte, 256)
	c.call("cuDeviceGetName", uintptr(unsafe.Pointer(&nb[0])), 255, uintptr(dev))
	c.name = cString(&nb[0])
	// 0x04 = CU_CTX_SCHED_BLOCKING_SYNC: wait for the GPU without spinning a CPU core
	if err := c.call("cuCtxCreate_v2", uintptr(unsafe.Pointer(&c.ctx)), 0x04, uintptr(dev)); err != nil {
		return nil, err
	}
	err := c.call("cuModuleLoadData", uintptr(unsafe.Pointer(&c.mod)), uintptr(unsafe.Pointer(&kernelCubin[0])))
	if err != nil {
		ptx := append(append([]byte{}, kernelPTX...), 0)
		err2 := c.call("cuModuleLoadData", uintptr(unsafe.Pointer(&c.mod)), uintptr(unsafe.Pointer(&ptx[0])))
		runtime.KeepAlive(ptx)
		if err2 != nil {
			c.close()
			return nil, fmt.Errorf("could not load the GPU kernel: %v; %v", err, err2)
		}
		c.name += " (PTX)"
	}
	fn := append([]byte("guess"), 0)
	if err := c.call("cuModuleGetFunction", uintptr(unsafe.Pointer(&c.fn)), c.mod, uintptr(unsafe.Pointer(&fn[0]))); err != nil {
		c.close()
		return nil, err
	}
	return c, nil
}

func (c *winCUDA) device() string { return c.name }

func (c *winCUDA) alloc(n uint64) (uint64, error) {
	var p uint64
	err := c.call("cuMemAlloc_v2", uintptr(unsafe.Pointer(&p)), uintptr(n))
	return p, err
}
func (c *winCUDA) free(p uint64) { c.call("cuMemFree_v2", uintptr(p)) }
func (c *winCUDA) htod(dst uint64, src unsafe.Pointer, n uint64) error {
	err := c.call("cuMemcpyHtoD_v2", uintptr(dst), uintptr(src), uintptr(n))
	runtime.KeepAlive(src)
	return err
}
func (c *winCUDA) dtoh(dst unsafe.Pointer, src uint64, n uint64) error {
	err := c.call("cuMemcpyDtoH_v2", uintptr(dst), uintptr(src), uintptr(n))
	runtime.KeepAlive(dst)
	return err
}
func (c *winCUDA) memset32(dst uint64, v uint32, n uint64) error {
	return c.call("cuMemsetD32_v2", uintptr(dst), uintptr(v), uintptr(n))
}
func (c *winCUDA) launch(grid, block uint32, params []unsafe.Pointer) error {
	err := c.call("cuLaunchKernel", c.fn, uintptr(grid), 1, 1, uintptr(block), 1, 1, 0, 0,
		uintptr(unsafe.Pointer(&params[0])), 0)
	runtime.KeepAlive(params)
	return err
}
func (c *winCUDA) sync() error { return c.call("cuCtxSynchronize") }
func (c *winCUDA) close() {
	if c.mod != 0 {
		c.call("cuModuleUnload", c.mod)
	}
	if c.ctx != 0 {
		c.call("cuCtxDestroy_v2", c.ctx)
	}
}

// A CUDA context is current only on the OS thread that made it. Go moves goroutines between
// threads, so the main goroutine (which makes every CUDA call) stays on the main thread.
func init() { runtime.LockOSThread() }
