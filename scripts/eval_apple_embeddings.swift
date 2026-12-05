// Optional offline Chinese sentence embeddings for the retrieval evaluation.
import Foundation
import NaturalLanguage

guard let model = NLEmbedding.sentenceEmbedding(for: .simplifiedChinese) else {
    FileHandle.standardError.write(Data("找不到系统简体中文句向量模型\n".utf8))
    exit(1)
}
let input = try JSONDecoder().decode([String].self, from: FileHandle.standardInput.readDataToEndOfFile())
let vectors = try input.map { text in
    guard let vector = model.vector(for: text) else {
        throw CocoaError(.coderInvalidValue)
    }
    return vector
}
try FileHandle.standardOutput.write(contentsOf: JSONEncoder().encode(vectors))
