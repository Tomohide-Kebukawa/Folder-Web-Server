//
//  getIcon.swift
//  getIcon
//
//  Created by 癸生川知秀 on 2025/09/14.
//
// swiftc getIcon.swift -o getIcon

// getIcon.swift

// 引数1：ファイル／フォルダーパス
// 引数2：アイコンサイズ（省略可能）
// 戻り値：Base64でエンコードされたPNG画像


import Foundation
import AppKit
import QuickLookThumbnailing

// MARK: --- 引数の解析 ---

let arguments = CommandLine.arguments

guard arguments.count > 1 else {
	fputs("Usage: ./folderIconToBase64 <folder_path> [size]\n", stderr)
	exit(1)
}

let folderPath = arguments[1]
let sizeValue = arguments.count > 2 ? (Double(arguments[2]) ?? 32.0) : 32.0
let targetSize = CGSize(width: sizeValue, height: sizeValue)

// MARK: --- ファイルURLの解決 ---

// パスが ~ で始まる場合などを考慮し、標準化する
let fileURL = URL(fileURLWithPath: (folderPath as NSString).expandingTildeInPath)

// パスの存在確認
if !FileManager.default.fileExists(atPath: fileURL.path) {
	fputs("Error: File does not exist at path: \(fileURL.path)\n", stderr)
	exit(1)
}

// MARK: --- フォルダーアイコンのリクエスト ---

let semaphore = DispatchSemaphore(value: 0)
var base64Result: String? = nil

// 1. リクエストの構成を変更
let request = QLThumbnailGenerator.Request(
	fileAt: fileURL,
	size: targetSize,
	scale: NSScreen.main?.backingScaleFactor ?? 2.0,
	representationTypes: .icon // .thumbnailより.iconの方がタグ色が反映されやすい場合があります
)

// 2. 制限を緩和（キャッシュがなくても強制生成）
let generator = QLThumbnailGenerator.shared
generator.generateBestRepresentation(for: request) { (thumbnail, error) in
	if let error = error {
		// ここでエラーが出た場合、詳細をstderrに出力
		fputs("Detailed Error: \(error.localizedDescription)\n", stderr)
	} else if let cgImage = thumbnail?.cgImage {
		let nsImage = NSImage(cgImage: cgImage, size: targetSize)
		
		if let tiffData = nsImage.tiffRepresentation,
		   let bitmapImage = NSBitmapImageRep(data: tiffData),
		   let pngData = bitmapImage.representation(using: .png, properties: [:]) {
			base64Result = pngData.base64EncodedString()
		}
	}
	semaphore.signal()
}

_ = semaphore.wait(timeout: .now() + 5.0)

if let result = base64Result {
	print(result)
	exit(0)
} else {
	fputs("Failed: Could not generate base64 data.\n", stderr)
	exit(1)
}


//import Foundation
//import AppKit
//import QuickLookThumbnailing
//
//// --- 引数の解析 ---
//let arguments = CommandLine.arguments
//
//guard arguments.count > 1 else {
//	fputs("Usage: ./folderIconToBase64 <folder_path> [size]\n", stderr)
//	exit(1)
//}
//
//let folderPath = arguments[1]
//let sizeValue = arguments.count > 2 ? (Double(arguments[2]) ?? 32.0) : 32.0
//let targetSize = CGSize(width: sizeValue, height: sizeValue)
//
//// --- メイン処理 ---
//let fileURL = URL(fileURLWithPath: folderPath)
//let semaphore = DispatchSemaphore(value: 0)
//var base64Result: String? = nil
//
//// QuickLookによるサムネイル生成リクエスト
//let request = QLThumbnailGenerator.Request(
//	fileAt: fileURL,
//	size: targetSize,
//	scale: 2.0, // 高精細(Retina)対応
//	representationTypes: .thumbnail
//)
//
//QLThumbnailGenerator.shared.generateRepresentations(for: request) { (thumbnail, type, error) in
//	if let error = error {
//		fputs("Error: \(error.localizedDescription)\n", stderr)
//	} else if let cgImage = thumbnail?.cgImage {
//		// CGImage -> NSImage -> PNG Data -> Base64
//		let nsImage = NSImage(cgImage: cgImage, size: targetSize)
//		
//		if let tiffData = nsImage.tiffRepresentation,
//		   let bitmapImage = NSBitmapImageRep(data: tiffData),
//		   let pngData = bitmapImage.representation(using: .png, properties: [:]) {
//			base64Result = pngData.base64EncodedString()
//		}
//	}
//	semaphore.signal()
//}
//
//// 非同期処理の完了を待機
//_ = semaphore.wait(timeout: .now() + 5.0)
//
//// --- 結果の出力 ---
//if let result = base64Result {
//	print(result) // 標準出力にBase64を書き出し
//	exit(0)
//} else {
//	fputs("Failed to generate thumbnail.\n", stderr)
//	exit(1)
//}
