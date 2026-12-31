# Original synthetic MIT Zilant Inline RBS v1 fixture.
class Visibility
  private attr_reader :secret
  #: Integer
  private def hidden_value
    1
  end
  # @rbs skip
  private def skipped
  end
  public
  # @rbs (Integer) -> Integer
  def endless(x) = x
  # @rbs inherits Base[T]
  # @rbs class Box[T]
  class Box < Base
  end
  # @rbs module Mix : _Each[String]
  module Mix
  end
  # @rbs skip
  alias hidden_alias secret
  attr_reader :named
  private :named
end
