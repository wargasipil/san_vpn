# The Go core (gomobile): its Java classes are called from native code by
# name, so R8 must neither rename nor drop them.
-keep class go.** { *; }
-keep class com.wargasipil.sanvpn.** { *; }
-keep class id.getresolved.sanvpn.CoreCallback { *; }
