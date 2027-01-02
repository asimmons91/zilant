# Synthetic F19 fixture (original MIT).
module Game
  class Runner
    def nested_only
      :nested
    end
  end
end

class NestedGame
  def run; args.outputs[:nested] = []; end
end
