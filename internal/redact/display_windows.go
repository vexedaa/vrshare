package redact

import (
	"fmt"
	"image"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Use the same output index as ddagrab. EnumDisplayMonitors can return a
// different order, silently sharing the wrong display on a multi-monitor PC.
func displayBounds(index int, dup *duplicator) (image.Rectangle, error) {
	var empty image.Rectangle
	iid, err := windows.GUIDFromString("{770aae78-f26f-4dba-a829-253c83d1b387}") // IDXGIFactory1
	if err != nil {
		return empty, err
	}
	var factory, adapter, output *dxgiObject
	create := windows.NewLazySystemDLL("dxgi.dll").NewProc("CreateDXGIFactory1")
	hr, _, _ := create.Call(uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory)))
	if int32(hr) < 0 {
		return empty, fmt.Errorf("creating DXGI factory: %#x", hr)
	}
	defer factory.release()

	// IDXGIFactory1::EnumAdapters1, IDXGIAdapter::EnumOutputs
	if factory.call(12, 0, uintptr(unsafe.Pointer(&adapter))) != 0 {
		return empty, fmt.Errorf("default display adapter unavailable")
	}
	defer adapter.release()
	if adapter.call(7, uintptr(index), uintptr(unsafe.Pointer(&output))) != 0 {
		return empty, fmt.Errorf("display %d unavailable", index+1)
	}
	defer output.release()
	var desc struct {
		name               [32]uint16
		coords             windows.Rect
		attached, rotation uint32
		monitor            uintptr
	}
	// IDXGIOutput::GetDesc
	if output.call(7, uintptr(unsafe.Pointer(&desc))) != 0 || desc.attached == 0 || rectangle(desc.coords).Empty() {
		return empty, fmt.Errorf("cannot read display %d bounds", index+1)
	}
	bounds := rectangle(desc.coords)
	// Desktop Duplication returns unrotated surfaces. Use the GDI path for
	// rotated displays so window coordinates still line up.
	if dup != nil && desc.rotation == 1 {
		dup.init(adapter, output, bounds)
	}
	return bounds, nil
}

type dxgiObject struct{ vtable *[48]uintptr }

//go:uintptrescapes
func (o *dxgiObject) call(index int, args ...uintptr) uintptr {
	hr, _, _ := syscall.SyscallN(o.vtable[index], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return hr
}

func (o *dxgiObject) release() {
	if o != nil {
		o.call(2)
	}
}

func (o *dxgiObject) query(iid *windows.GUID) *dxgiObject {
	var result *dxgiObject
	if o.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&result))) != 0 {
		return nil
	}
	return result
}

// Copy the latest DXGI frame to a CPU-readable staging texture. This keeps
// the slower GDI readback out of the hot path on supported displays.
type duplicator struct {
	device, context, output, staging *dxgiObject
}

func (d *duplicator) close() {
	d.staging.release()
	d.output.release()
	d.context.release()
	d.device.release()
	*d = duplicator{}
}

func (d *duplicator) init(adapter, output *dxgiObject, bounds image.Rectangle) {
	iid, _ := windows.GUIDFromString("{00cddea8-939b-4b83-a340-a685226666cc}") // IDXGIOutput1
	out := output.query(&iid)
	if out == nil {
		return
	}
	defer out.release()
	defer func() {
		if d.output == nil {
			d.close()
		}
	}()

	create := windows.NewLazySystemDLL("d3d11.dll").NewProc("D3D11CreateDevice")
	const sdkVersion = 7
	hr, _, _ := create.Call(uintptr(unsafe.Pointer(adapter)), 0, 0, 0, 0, 0, sdkVersion,
		uintptr(unsafe.Pointer(&d.device)), 0, uintptr(unsafe.Pointer(&d.context)))
	if int32(hr) < 0 {
		return
	}
	// D3D11_TEXTURE2D_DESC, B8G8R8A8_UNORM, STAGING, CPU_ACCESS_READ.
	desc := [11]uint32{uint32(bounds.Dx()), uint32(bounds.Dy()), 1, 1, 87, 1, 0, 3, 0, 0x20000, 0}
	if d.device.call(5, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&d.staging))) != 0 {
		return
	}
	out.call(22, uintptr(unsafe.Pointer(d.device)), uintptr(unsafe.Pointer(&d.output))) // DuplicateOutput
}

var textureIID, _ = windows.GUIDFromString("{6f15aaf2-d208-4e89-9ab4-489535d34f9c}") // ID3D11Texture2D

// grab returns true when frame contains a usable image. On a timeout we
// may repeat only a previously masked frame from the same connection.
func (d *duplicator) grab(frame []byte, stride int, repeat bool) bool {
	if d.output == nil {
		return false
	}
	var info [48]byte // DXGI_OUTDUPL_FRAME_INFO
	var resource *dxgiObject
	const waitTimeout = 0x887a0027
	hr := d.output.call(8, 0, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&resource))) // AcquireNextFrame
	if uint32(hr) == waitTimeout {
		return repeat
	}
	if hr != 0 {
		d.close()
		return false
	}
	defer d.output.call(14) // ReleaseFrame
	defer resource.release()
	texture := resource.query(&textureIID)
	if texture == nil {
		return false
	}
	defer texture.release()
	stage := uintptr(unsafe.Pointer(d.staging))
	d.context.call(47, stage, uintptr(unsafe.Pointer(texture))) // CopyResource
	var mapped struct {
		data                 *byte
		rowPitch, depthPitch uint32
	}
	if d.context.call(14, stage, 0, 1, 0, uintptr(unsafe.Pointer(&mapped))) != 0 {
		return false
	} // Map(READ)
	defer d.context.call(15, stage, 0) // Unmap
	pitch := int(mapped.rowPitch)
	if pitch < stride || mapped.data == nil {
		return false
	}
	src := unsafe.Slice(mapped.data, pitch*(len(frame)/stride))
	for offset := 0; offset < len(frame); offset += stride {
		copy(frame[offset:offset+stride], src[:stride])
		src = src[pitch:]
	}
	return true
}
