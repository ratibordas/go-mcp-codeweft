import Foundation
import NaturalLanguage
let e = NLEmbedding.sentenceEmbedding(for:.english)!
print("revision", e.revision)
fflush(stdout)
while let s = readLine(){
  let v = e.vector(for:s)!
  print(String(data:try! JSONEncoder().encode(v), encoding:.utf8)!)
  fflush(stdout)
}
