// Код gRPC из proto/render/v1/render.proto. protox — компилятор proto на Rust: protoc ставить не нужно.
fn main() -> Result<(), Box<dyn std::error::Error>> {
    println!("cargo:rerun-if-changed=../proto/render/v1/render.proto");
    let files = protox::compile(["render/v1/render.proto"], ["../proto"])?;
    tonic_prost_build::configure()
        .build_client(false)
        .compile_fds(files)?;
    Ok(())
}
