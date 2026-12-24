//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

// ---------- DLLs e funções ----------

var (
	user32        = syscall.NewLazyDLL("user32.dll")
	shell32       = syscall.NewLazyDLL("shell32.dll")
	gdi32         = syscall.NewLazyDLL("gdi32.dll")
	kernel32      = syscall.NewLazyDLL("kernel32.dll")
	setupapi      = syscall.NewLazyDLL("setupapi.dll")
	hiddll        = syscall.NewLazyDLL("hid.dll")
	advapi32      = syscall.NewLazyDLL("advapi32.dll")
	bluetoothapis = syscall.NewLazyDLL("bluetoothapis.dll")

	pRegisterClassExW         = user32.NewProc("RegisterClassExW")
	pCreateWindowExW          = user32.NewProc("CreateWindowExW")
	pDefWindowProcW           = user32.NewProc("DefWindowProcW")
	pGetMessageW              = user32.NewProc("GetMessageW")
	pTranslateMessage         = user32.NewProc("TranslateMessage")
	pDispatchMessageW         = user32.NewProc("DispatchMessageW")
	pPostMessageW             = user32.NewProc("PostMessageW")
	pPostQuitMessage          = user32.NewProc("PostQuitMessage")
	pCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	pAppendMenuW              = user32.NewProc("AppendMenuW")
	pTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	pDestroyMenu              = user32.NewProc("DestroyMenu")
	pSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	pGetCursorPos             = user32.NewProc("GetCursorPos")
	pRegisterWindowMessageW   = user32.NewProc("RegisterWindowMessageW")
	pDestroyIcon              = user32.NewProc("DestroyIcon")
	pCreateIconIndirect       = user32.NewProc("CreateIconIndirect")
	pGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	pSetTimer                 = user32.NewProc("SetTimer")
	pKillTimer                = user32.NewProc("KillTimer")
	pSetProcessDPIAware       = user32.NewProc("SetProcessDPIAware")
	pDestroyWindow            = user32.NewProc("DestroyWindow")
	pGetSysColor              = user32.NewProc("GetSysColor")
	pSetMenuItemInfoW         = user32.NewProc("SetMenuItemInfoW")
	pMessageBoxW              = user32.NewProc("MessageBoxW")
	pShellNotifyIconW         = shell32.NewProc("Shell_NotifyIconW")
	pShellExecuteW            = shell32.NewProc("ShellExecuteW")
	pCreateDIBSection         = gdi32.NewProc("CreateDIBSection")
	pCreateBitmap             = gdi32.NewProc("CreateBitmap")
	pDeleteObject             = gdi32.NewProc("DeleteObject")
	pCreateMutexW             = kernel32.NewProc("CreateMutexW")
	pCreateEventW             = kernel32.NewProc("CreateEventW")
	pResetEvent               = kernel32.NewProc("ResetEvent")
	pCancelIo                 = kernel32.NewProc("CancelIo")
	pGetOverlappedResult      = kernel32.NewProc("GetOverlappedResult")
	pGetModuleHandleW         = kernel32.NewProc("GetModuleHandleW")
	pReadFile                 = kernel32.NewProc("ReadFile")
	pWriteFile                = kernel32.NewProc("WriteFile")
	pSetupDiGetClassDevsW     = setupapi.NewProc("SetupDiGetClassDevsW")
	pSetupDiEnumDeviceInfo    = setupapi.NewProc("SetupDiEnumDeviceInfo")
	pSetupDiGetDevicePropW    = setupapi.NewProc("SetupDiGetDevicePropertyW")
	pSetupDiGetInstanceIdW    = setupapi.NewProc("SetupDiGetDeviceInstanceIdW")
	pSetupDiDestroyList       = setupapi.NewProc("SetupDiDestroyDeviceInfoList")
	pSetupDiEnumInterfaces    = setupapi.NewProc("SetupDiEnumDeviceInterfaces")
	pSetupDiGetIfaceDetailW   = setupapi.NewProc("SetupDiGetDeviceInterfaceDetailW")
	pHidD_GetHidGuid          = hiddll.NewProc("HidD_GetHidGuid")
	pHidD_GetAttributes       = hiddll.NewProc("HidD_GetAttributes")
	pHidD_GetPreparsedData    = hiddll.NewProc("HidD_GetPreparsedData")
	pHidD_FreePreparsedData   = hiddll.NewProc("HidD_FreePreparsedData")
	pHidD_GetProductString    = hiddll.NewProc("HidD_GetProductString")
	pHidD_FlushQueue          = hiddll.NewProc("HidD_FlushQueue")
	pHidP_GetCaps             = hiddll.NewProc("HidP_GetCaps")
	pRegCreateKeyExW          = advapi32.NewProc("RegCreateKeyExW")
	pRegOpenKeyExW            = advapi32.NewProc("RegOpenKeyExW")
	pRegSetValueExW           = advapi32.NewProc("RegSetValueExW")
	pRegQueryValueExW         = advapi32.NewProc("RegQueryValueExW")
	pRegDeleteValueW          = advapi32.NewProc("RegDeleteValueW")
	pRegCloseKey              = advapi32.NewProc("RegCloseKey")
	pBluetoothGATTGetServices = bluetoothapis.NewProc("BluetoothGATTGetServices")
	pBluetoothGATTGetChars    = bluetoothapis.NewProc("BluetoothGATTGetCharacteristics")
	pBluetoothGATTGetCharVal  = bluetoothapis.NewProc("BluetoothGATTGetCharacteristicValue")
	pHidD_SetFeature          = hiddll.NewProc("HidD_SetFeature")
	pHidD_GetFeature          = hiddll.NewProc("HidD_GetFeature")
	pHidD_GetInputReport      = hiddll.NewProc("HidD_GetInputReport")
	pHidD_GetManufacturerStr  = hiddll.NewProc("HidD_GetManufacturerString")
	pHidP_GetValueCaps        = hiddll.NewProc("HidP_GetValueCaps")
	pHidP_GetUsageValue       = hiddll.NewProc("HidP_GetUsageValue")
	xinput                    = syscall.NewLazyDLL("xinput1_4.dll")
	pXInputGetBatteryInfo     = xinput.NewProc("XInputGetBatteryInformation")

	// faixa na barra de tarefas
	pFindWindowW                  = user32.NewProc("FindWindowW")
	pFindWindowExW                = user32.NewProc("FindWindowExW")
	pGetWindowRect                = user32.NewProc("GetWindowRect")
	pUpdateLayeredWindow          = user32.NewProc("UpdateLayeredWindow")
	pShowWindow                   = user32.NewProc("ShowWindow")
	pSetWindowPos                 = user32.NewProc("SetWindowPos")
	pGetDC                        = user32.NewProc("GetDC")
	pReleaseDC                    = user32.NewProc("ReleaseDC")
	pSetCapture                   = user32.NewProc("SetCapture")
	pReleaseCapture               = user32.NewProc("ReleaseCapture")
	pGetForegroundWindow          = user32.NewProc("GetForegroundWindow")
	pMonitorFromWindow            = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfoW              = user32.NewProc("GetMonitorInfoW")
	pGetClassNameW                = user32.NewProc("GetClassNameW")
	pIsWindowVisible              = user32.NewProc("IsWindowVisible")
	pLoadCursorW                  = user32.NewProc("LoadCursorW")
	pCreateCompatibleDC           = gdi32.NewProc("CreateCompatibleDC")
	pDeleteDC                     = gdi32.NewProc("DeleteDC")
	pSelectObject                 = gdi32.NewProc("SelectObject")
	pSHQueryUserNotificationState = shell32.NewProc("SHQueryUserNotificationState")
)

// ---------- Constantes ----------

const (
	WM_DESTROY       = 0x0002
	WM_CLOSE         = 0x0010
	WM_NULL          = 0x0000
	WM_TIMER         = 0x0113
	WM_SETTINGCHANGE = 0x001A
	WM_DISPLAYCHANGE = 0x007E
	WM_LBUTTONUP     = 0x0202
	WM_RBUTTONUP     = 0x0205
	WM_CONTEXTMENU   = 0x007B
	WM_APP           = 0x8000
	WM_MOUSEMOVE     = 0x0200
	WM_LBUTTONDOWN   = 0x0201
	WM_RBUTTONDOWN   = 0x0204
	WM_MOUSEACTIVATE = 0x0021
	WM_SETCURSOR     = 0x0020
	MA_NOACTIVATE    = 3

	WS_POPUP         = 0x80000000
	WS_EX_LAYERED    = 0x00080000
	WS_EX_TOOLWINDOW = 0x00000080
	WS_EX_TOPMOST    = 0x00000008
	WS_EX_NOACTIVATE = 0x08000000

	SW_HIDE           = 0
	SW_SHOWNOACTIVATE = 4
	SWP_NOSIZE        = 0x1
	SWP_NOMOVE        = 0x2
	SWP_NOACTIVATE    = 0x10
	HWND_TOPMOST      = ^uintptr(0) // -1
	ULW_ALPHA         = 0x2
	AC_SRC_ALPHA      = 0x1
	IDC_SIZEALL       = 32646
	IDC_ARROW         = 32512

	MONITOR_DEFAULTTONEAREST = 2

	NIM_ADD    = 0
	NIM_MODIFY = 1
	NIM_DELETE = 2

	NIF_MESSAGE = 0x1
	NIF_ICON    = 0x2
	NIF_TIP     = 0x4
	NIF_INFO    = 0x10
	NIF_SHOWTIP = 0x80

	NIIF_WARNING = 0x2

	MF_STRING    = 0x0
	MF_GRAYED    = 0x1
	MF_CHECKED   = 0x8
	MF_POPUP     = 0x10
	MF_SEPARATOR = 0x800

	TPM_RIGHTBUTTON = 0x2
	TPM_NONOTIFY    = 0x80
	TPM_RETURNCMD   = 0x100

	SM_CXSMICON = 49

	COLOR_MENUTEXT = 7
	MIIM_BITMAP    = 0x80

	WS_OVERLAPPEDWINDOW = 0x00CF0000

	DIGCF_PRESENT         = 0x2
	DIGCF_ALLCLASSES      = 0x4
	DIGCF_DEVICEINTERFACE = 0x10

	GENERIC_READ         = 0x80000000
	GENERIC_WRITE        = 0x40000000
	FILE_SHARE_READ      = 0x1
	FILE_SHARE_WRITE     = 0x2
	OPEN_EXISTING        = 3
	FILE_FLAG_OVERLAPPED = 0x40000000

	ERROR_IO_PENDING     = 997
	ERROR_ALREADY_EXISTS = 183
	WAIT_OBJECT_0        = 0
	HIDP_STATUS_SUCCESS  = 0x00110000
	HKEY_CURRENT_USER    = 0x80000001
	KEY_READ             = 0x20019
	KEY_WRITE            = 0x20006
	REG_SZ               = 1
	REG_DWORD            = 4
	DEVPROP_TYPE_BYTE    = 0x03
	DEVPROP_TYPE_STRING  = 0x12
	DEVPROP_TYPE_BOOLEAN = 0x11
	INVALID_HANDLE_VALUE = ^uintptr(0)
)

// ---------- Estruturas ----------

type GUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type POINT struct{ X, Y int32 }

type MSG struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
	Private uint32
}

type WNDCLASSEXW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type NOTIFYICONDATAW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         GUID
	HBalloonIcon     uintptr
}

type MENUITEMINFOW struct {
	CbSize        uint32
	FMask         uint32
	FType         uint32
	FState        uint32
	WID           uint32
	HSubMenu      uintptr
	HbmpChecked   uintptr
	HbmpUnchecked uintptr
	DwItemData    uintptr
	DwTypeData    *uint16
	Cch           uint32
	HbmpItem      uintptr
}

type ICONINFO struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type BITMAPINFOHEADER struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type BITMAPINFO struct {
	Header BITMAPINFOHEADER
	Colors [1]uint32
}

type SP_DEVINFO_DATA struct {
	CbSize    uint32
	ClassGuid GUID
	DevInst   uint32
	Reserved  uintptr
}

type SP_DEVICE_INTERFACE_DATA struct {
	CbSize             uint32
	InterfaceClassGuid GUID
	Flags              uint32
	Reserved           uintptr
}

type DEVPROPKEY struct {
	Fmtid GUID
	Pid   uint32
}

type HIDD_ATTRIBUTES struct {
	Size          uint32
	VendorID      uint16
	ProductID     uint16
	VersionNumber uint16
	_             uint16
}

type HIDP_CAPS struct {
	Usage                     uint16
	UsagePage                 uint16
	InputReportByteLength     uint16
	OutputReportByteLength    uint16
	FeatureReportByteLength   uint16
	Reserved                  [17]uint16
	NumberLinkCollectionNodes uint16
	NumberInputButtonCaps     uint16
	NumberInputValueCaps      uint16
	NumberInputDataIndices    uint16
	NumberOutputButtonCaps    uint16
	NumberOutputValueCaps     uint16
	NumberOutputDataIndices   uint16
	NumberFeatureButtonCaps   uint16
	NumberFeatureValueCaps    uint16
	NumberFeatureDataIndices  uint16
}

type RECT struct{ Left, Top, Right, Bottom int32 }

type SIZE struct{ CX, CY int32 }

type BLENDFUNCTION struct {
	BlendOp             byte
	BlendFlags          byte
	SourceConstantAlpha byte
	AlphaFormat         byte
}

type MONITORINFO struct {
	CbSize    uint32
	RcMonitor RECT
	RcWork    RECT
	DwFlags   uint32
}

// tamanhos conferidos em tempo de compilação (64 bits)
var _ = [1]struct{}{}[unsafe.Sizeof(MONITORINFO{})-40]

type OVERLAPPED struct {
	Internal     uintptr
	InternalHigh uintptr
	Offset       uint32
	OffsetHigh   uint32
	HEvent       uintptr
}

// ---------- Utilitários ----------

func u16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

// copia string para array UTF-16 de tamanho fixo (com truncamento seguro)
func copyU16(dst []uint16, s string) {
	src, _ := syscall.UTF16FromString(s)
	if len(src) > len(dst) {
		src = src[:len(dst)]
		src[len(src)-1] = 0
	}
	copy(dst, src)
	for i := len(src); i < len(dst); i++ {
		dst[i] = 0
	}
}

func mustGUID(s string) GUID {
	// formato: XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX
	var g GUID
	hex := func(str string) uint64 {
		var v uint64
		for _, c := range str {
			v <<= 4
			switch {
			case c >= '0' && c <= '9':
				v |= uint64(c - '0')
			case c >= 'a' && c <= 'f':
				v |= uint64(c-'a') + 10
			case c >= 'A' && c <= 'F':
				v |= uint64(c-'A') + 10
			}
		}
		return v
	}
	g.Data1 = uint32(hex(s[0:8]))
	g.Data2 = uint16(hex(s[9:13]))
	g.Data3 = uint16(hex(s[14:18]))
	g.Data4[0] = byte(hex(s[19:21]))
	g.Data4[1] = byte(hex(s[21:23]))
	for i := 0; i < 6; i++ {
		g.Data4[2+i] = byte(hex(s[24+i*2 : 26+i*2]))
	}
	return g
}

func loword(v uintptr) uint32 { return uint32(v & 0xFFFF) }

var _ = unsafe.Sizeof(0)
