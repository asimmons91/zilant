# Original synthetic MIT F15 accepted inline corpus fixture.
class Greeter
  # @rbs (String name) -> String
  def greet(name)
    "Hello #{name}"
  end

  # @rbs () -> bool
  def ready?
    true
  end
end
