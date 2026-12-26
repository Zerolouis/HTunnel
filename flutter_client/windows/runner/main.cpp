#include <flutter/dart_project.h>
#include <flutter/flutter_view_controller.h>
#include <windows.h>
#include <sddl.h>
#include <string>
#include <vector>

// Coordinate with the original Avalonia app, including its tray wake event.
static HANDLE AcquireDesktop() {
  HANDLE token;
  if (!OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &token)) return nullptr;
  DWORD size = 0;
  GetTokenInformation(token, TokenUser, nullptr, 0, &size);
  std::vector<BYTE> data(size);
  BOOL ok = GetTokenInformation(token, TokenUser, data.data(), size, &size);
  CloseHandle(token);
  LPWSTR sid = nullptr;
  if (!ok || !ConvertSidToStringSidW(
      reinterpret_cast<TOKEN_USER*>(data.data())->User.Sid, &sid)) return nullptr;
  std::wstring name = std::wstring(L"Local\\HTunnel.Desktop-") + sid;
  LocalFree(sid);
  HANDLE mutex = CreateMutexW(nullptr, FALSE, name.c_str());
  if (!mutex) return nullptr;
  DWORD status = WaitForSingleObject(mutex, 0);
  if (status == WAIT_OBJECT_0 || status == WAIT_ABANDONED) return mutex;
  CloseHandle(mutex);
  HANDLE event = OpenEventW(EVENT_MODIFY_STATE, FALSE, (name + L"-show").c_str());
  if (event) {
    SetEvent(event);
    CloseHandle(event);
  } else if (HWND hwnd = FindWindowW(L"HTUNNEL_FLUTTER_WINDOW", nullptr)) {
    ShowWindow(hwnd, IsIconic(hwnd) ? SW_RESTORE : SW_SHOW);
    SetForegroundWindow(hwnd);
  }
  return nullptr;
}

#include "flutter_window.h"
#include "utils.h"

int APIENTRY wWinMain(_In_ HINSTANCE instance, _In_opt_ HINSTANCE prev,
                      _In_ wchar_t *command_line, _In_ int show_command) {
  HANDLE mutex = AcquireDesktop();
  if (!mutex) return EXIT_SUCCESS;
  // Attach to console when present (e.g., 'flutter run') or create a
  // new console when running with a debugger.
  if (!::AttachConsole(ATTACH_PARENT_PROCESS) && ::IsDebuggerPresent()) {
    CreateAndAttachConsole();
  }

  // Initialize COM, so that it is available for use in the library and/or
  // plugins.
  ::CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);

  flutter::DartProject project(L"data");

  std::vector<std::string> command_line_arguments =
      GetCommandLineArguments();

  project.set_dart_entrypoint_arguments(std::move(command_line_arguments));

  FlutterWindow window(project);
  Win32Window::Point origin(10, 10);
  Win32Window::Size size(1150, 730);
  if (!window.Create(L"HTunnel - Flutter", origin, size)) {
    return EXIT_FAILURE;
  }
  window.SetQuitOnClose(true);

  ::MSG msg;
  while (::GetMessage(&msg, nullptr, 0, 0)) {
    ::TranslateMessage(&msg);
    ::DispatchMessage(&msg);
  }

  ReleaseMutex(mutex);
  CloseHandle(mutex);
  ::CoUninitialize();
  return EXIT_SUCCESS;
}
