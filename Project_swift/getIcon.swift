//
//  getIcon.swift
//  Created by 癸生川知秀 on 2025/09/14.
//

import AppKit
import Darwin
import Foundation
import QuickLookThumbnailing
import UniformTypeIdentifiers

private struct IconRequest: Codable {
	let path: String
	let size: Double
}

private let scale = NSScreen.main?.backingScaleFactor ?? 2.0
private let iconTimeout: Double = 5
private let maxAgentIconSize: Double = 4096
private let maxRequestBytes = 32 * 1024
private let maxResponseBytes = 16 * 1024 * 1024

private func iconTarget(for fileURL: URL) -> URL {
	var target = fileURL
	var visitedPaths = Set<String>()
	while true {
		target = target.resolvingSymlinksInPath()
		guard visitedPaths.insert(target.path).inserted else { return fileURL }
		guard (try? target.resourceValues(forKeys: [.isAliasFileKey]).isAliasFile) == true else {
			return target
		}
		guard let resolved = try? URL(resolvingAliasFileAt: target, options: [.withoutUI, .withoutMounting]),
			  FileManager.default.fileExists(atPath: resolved.path) else {
			return fileURL
		}
		target = resolved
	}
}

private func quickLookIcon(for fileURL: URL, size: CGSize) -> Data? {
	let generator = QLThumbnailGenerator.shared
	let request = QLThumbnailGenerator.Request(
		fileAt: iconTarget(for: fileURL), size: size, scale: scale, representationTypes: .icon
	)
	let finished = DispatchSemaphore(value: 0)
	var result: Data?
	generator.generateBestRepresentation(for: request) { thumbnail, error in
		defer { finished.signal() }
		if let error {
			fputs("Detailed Error: \(error.localizedDescription)\n", stderr)
		} else if let image = thumbnail?.cgImage {
			result = pngData(from: NSImage(cgImage: image, size: size))
		}
	}
	guard finished.wait(timeout: .now() + iconTimeout) == .success else {
		generator.cancel(request)
		return nil
	}
	return result
}

private func pngData(from image: NSImage) -> Data? {
	guard let tiff = image.tiffRepresentation, let bitmap = NSBitmapImageRep(data: tiff) else {
		return nil
	}
	return bitmap.representation(using: .png, properties: [:])
}

private func standardIcon(for fileURL: URL, size: CGSize) -> Data? {
	let target = iconTarget(for: fileURL)
	let values = try? target.resourceValues(forKeys: [.isDirectoryKey, .contentTypeKey])
	let type = values?.isDirectory == true ? .folder : values?.contentType ?? .item
	let icon = NSWorkspace.shared.icon(for: type)
	let image = NSImage(size: size, flipped: false) { rect in
		icon.draw(in: rect)
		return true
	}
	return pngData(from: image)
}

private func socketPath() -> String? {
	let capacity = confstr(_CS_DARWIN_USER_TEMP_DIR, nil, 0)
	guard capacity > 0 else { return nil }
	var directory = [CChar](repeating: 0, count: capacity)
	guard confstr(_CS_DARWIN_USER_TEMP_DIR, &directory, capacity) == capacity else { return nil }
	let directoryURL = URL(fileURLWithPath: String(cString: directory), isDirectory: true)
	return directoryURL.resolvingSymlinksInPath().appendingPathComponent("folder-web-getIcon.sock").path
}

private func socketAddress(for path: String) -> sockaddr_un? {
	var address = sockaddr_un()
	address.sun_len = UInt8(MemoryLayout<sockaddr_un>.size)
	address.sun_family = sa_family_t(AF_UNIX)
	let pathBytes = path.utf8CString
	guard pathBytes.count <= MemoryLayout.size(ofValue: address.sun_path) else { return nil }
	withUnsafeMutableBytes(of: &address.sun_path) { destination in
		pathBytes.withUnsafeBytes { destination.copyBytes(from: $0) }
	}
	return address
}

private func prepareSocket(_ fd: Int32, timeout: Int) -> Bool {
	var peerUID: uid_t = 0
	var peerGID: gid_t = 0
	var noSignal: Int32 = 1
	var deadline = timeval(tv_sec: timeout, tv_usec: 0)
	let deadlineSize = socklen_t(MemoryLayout<timeval>.size)
	return getpeereid(fd, &peerUID, &peerGID) == 0 && peerUID == geteuid()
		&& setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &noSignal, socklen_t(MemoryLayout<Int32>.size)) == 0
		&& setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &deadline, deadlineSize) == 0
		&& setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &deadline, deadlineSize) == 0
}

// Each connection carries one request and one response. EOF marks the end of each payload.
private func readSocket(_ fd: Int32, limit: Int) -> Data? {
	var data = Data()
	var buffer = [UInt8](repeating: 0, count: 8192)
	let capacity = buffer.count
	while true {
		let count = read(fd, &buffer, capacity)
		if count == 0 { return data }
		guard count > 0, count <= limit - data.count else { return nil }
		data.append(contentsOf: buffer.prefix(count))
	}
}

private func writeSocket(_ fd: Int32, _ data: Data) -> Bool {
	data.withUnsafeBytes { bytes in
		var written = 0
		while written < bytes.count {
			let count = write(fd, bytes.baseAddress?.advanced(by: written), bytes.count - written)
			guard count > 0 else { return false }
			written += count
		}
		return true
	}
}

private func requestAgentIcon(_ request: IconRequest) -> Data? {
	guard let path = socketPath(), var address = socketAddress(for: path), let payload = try? JSONEncoder().encode(request) else { return nil }
	let fd = socket(AF_UNIX, SOCK_STREAM, 0)
	guard fd >= 0 else { return nil }
	defer { close(fd) }

	// An unavailable or overloaded agent should not block the fallback.
	guard fcntl(fd, F_SETFL, O_NONBLOCK) == 0 else { return nil }
	let connected = withSocketAddress(&address) { connect(fd, $0, $1) }
	guard connected == 0, fcntl(fd, F_SETFL, 0) == 0, prepareSocket(fd, timeout: 7),
		  writeSocket(fd, payload), shutdown(fd, SHUT_WR) == 0,
		  let response = readSocket(fd, limit: maxResponseBytes), !response.isEmpty else { return nil }
	return response
}

private func serveConnection(_ fd: Int32) {
	defer { close(fd) }
	guard prepareSocket(fd, timeout: 2),
		  let payload = readSocket(fd, limit: maxRequestBytes),
		  let request = try? JSONDecoder().decode(IconRequest.self, from: payload),
		  request.path.hasPrefix("/"), request.size.isFinite, request.size > 0,
		  request.size <= maxAgentIconSize,
		  FileManager.default.fileExists(atPath: request.path) else { return }

	let size = CGSize(width: request.size, height: request.size)
	let url = URL(fileURLWithPath: request.path)
	if let png = quickLookIcon(for: url, size: size), png.count <= maxResponseBytes {
		_ = writeSocket(fd, png)
	}
}

private func withSocketAddress(
	_ address: inout sockaddr_un, _ body: (UnsafePointer<sockaddr>, socklen_t) -> Int32
) -> Int32 {
	withUnsafePointer(to: &address) { pointer in
		pointer.withMemoryRebound(to: sockaddr.self, capacity: 1) {
			body($0, socklen_t(MemoryLayout<sockaddr_un>.size))
		}
	}
}

private func agentError(_ message: String) -> Never {
	perror("getIcon: " + message)
	exit(1)
}

private func runAgent() -> Never {
	guard let path = socketPath(), var address = socketAddress(for: path) else {
		fputs("getIcon: Could not determine the LaunchAgent socket path.\n", stderr)
		exit(1)
	}

	// Hold the lock until process exit. Only the next agent may remove a stale socket.
	let lock = open(path + ".lock", O_CREAT | O_RDWR | O_NOFOLLOW | O_CLOEXEC, 0o600)
	guard lock >= 0, flock(lock, LOCK_EX | LOCK_NB) == 0 else { agentError("agent lock") }
	var existing = stat()
	if lstat(path, &existing) == 0 {
		guard existing.st_mode & S_IFMT == S_IFSOCK, existing.st_uid == geteuid() else {
			fputs("getIcon: The agent socket path is already in use.\n", stderr)
			exit(1)
		}
		guard unlink(path) == 0 else { agentError("remove stale socket") }
	} else if errno != ENOENT {
		agentError("inspect socket")
	}

	let listener = socket(AF_UNIX, SOCK_STREAM, 0)
	guard listener >= 0 else { agentError("create socket") }
	_ = umask(0o077)
	guard withSocketAddress(&address, { bind(listener, $0, $1) }) == 0,
		  chmod(path, 0o600) == 0, listen(listener, 64) == 0 else { agentError("listen") }
	let workers = DispatchQueue(label: "getIcon.agent", attributes: .concurrent)
	let slots = DispatchSemaphore(value: 8)
	while true {
		let connection = accept(listener, nil, nil)
		if connection < 0, errno == EINTR { continue }
		guard connection >= 0 else { agentError("accept") }
		slots.wait()
		workers.async {
			serveConnection(connection)
			slots.signal()
		}
	}
}

private func usage() -> Never {
	fputs("Usage: getIcon [-u user] [--] <path> [size]\n", stderr)
	exit(1)
}

if Bundle.main.bundleIdentifier == "home.server.folder.getIcon.login-item" {
	let application = NSApplication.shared
	_ = scale
	// Keep AppKit's main run loop available while serving socket requests.
	DispatchQueue.global(qos: .userInitiated).async { runAgent() }
	application.run()
	exit(0)
}

var arguments = Array(CommandLine.arguments.dropFirst())
if arguments == ["--agent"] {
	runAgent()
}
var user = ProcessInfo.processInfo.environment["GETICON_USER"]
if arguments.first == "-u" {
	guard arguments.count >= 3 else { usage() }
	user = arguments[1]
	arguments.removeFirst(2)
}
if arguments.first == "--" { arguments.removeFirst() }
guard let path = arguments.first else { usage() }

let sizeValue = arguments.dropFirst().first.flatMap(Double.init) ?? 32
let fileURL = URL(fileURLWithPath: (path as NSString).expandingTildeInPath)
guard FileManager.default.fileExists(atPath: fileURL.path) else {
	fputs("Error: File does not exist at path: \(fileURL.path)\n", stderr)
	exit(1)
}

let png: Data?
if let user, !user.isEmpty {
	guard user == NSUserName() || getpwnam(user)?.pointee.pw_uid == geteuid() else {
		fputs("getIcon: The LaunchAgent user must match the effective user.\n", stderr)
		exit(1)
	}
	let requestedSize = sizeValue.isFinite && sizeValue > 0 ? min(max(sizeValue, 1), maxAgentIconSize) : 32
	let request = IconRequest(path: fileURL.path, size: requestedSize)
	let size = CGSize(width: requestedSize, height: requestedSize)
	png = requestAgentIcon(request) ?? standardIcon(for: fileURL, size: size)
} else {
	let size = sizeValue.isFinite ? sizeValue : 32
	png = quickLookIcon(for: fileURL, size: CGSize(width: size, height: size))
}

guard let png else {
	fputs("Failed: Could not generate base64 data.\n", stderr)
	exit(1)
}
print(png.base64EncodedString())
