// Код gRPC из proto/media/v1/media.proto. protox — компилятор proto на Rust: protoc ставить не нужно.
fn main() -> Result<(), Box<dyn std::error::Error>> {
    println!("cargo:rerun-if-changed=../proto/media/v1/media.proto");
    let files = protox::compile(["media/v1/media.proto"], ["../proto"])?;
    tonic_prost_build::configure()
        .build_client(false)
        .compile_fds(files)?;
    Ok(())
}
